package deck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestAF1FirstCompleteListRetiresExamples(t *testing.T) {
	for _, emptyAccount := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty=%t", emptyAccount), func(t *testing.T) {
			dir := t.TempDir()
			s := &Service{}
			if err := s.openWorkspaceLocked(dir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.closeWorkspace() })
			if len(s.state.Projects) != 8 {
				t.Fatal("expected the eight examples")
			}
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users/example":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/users/example/repos":
					if emptyAccount {
						fmt.Fprint(w, `[]`)
						return
					}
					fmt.Fprint(w, `[{"id":11,"name":"repo","full_name":"example/repo"}]`)
				case "/repos/example/repo/readme":
					fmt.Fprint(w, "# Normal documentation")
				case "/repos/example/repo/languages":
					fmt.Fprint(w, `{}`)
				case "/repos/example/repo/commits", "/repos/example/repo/releases":
					fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					w.WriteHeader(404)
				}
			})
			if _, err := s.runSync(t.Context(), client, "example", true, false); err != nil {
				t.Fatal(err)
			}
			want := 1
			if emptyAccount {
				want = 0
			}
			snapshot, err := s.GetSnapshot()
			if err != nil || len(snapshot.Projects) != want || snapshot.Stats.Total != want || snapshot.Stats.Pinned != 0 {
				t.Errorf("examples leaked into the confirmed workspace: projects=%d stats=%+v err=%v", len(snapshot.Projects), snapshot.Stats, err)
			}
			if err := s.closeWorkspace(); err != nil {
				t.Fatal(err)
			}
			if err := s.openWorkspaceLocked(dir); err != nil {
				t.Fatal(err)
			}
			if len(s.state.Projects) != want {
				t.Errorf("restart has %d projects, want %d", len(s.state.Projects), want)
			}
		})
	}
}

func TestAF1SyncAttemptDoesNotAdvanceCompleteClock(t *testing.T) {
	var round atomic.Int32
	s := testSyncService(t)
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			if round.Load() == 3 {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `[{"id":11,"name":"repo","full_name":"example/repo","pushed_at":"2026-06-01T00:00:00Z"}]`)
		case "/repos/example/repo/readme":
			if round.Load() != 0 {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, "# Known content")
		case "/repos/example/repo/languages":
			if round.Load() == 2 {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{}`)
		case "/repos/example/repo/commits", "/repos/example/repo/releases":
			if round.Load() == 2 {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	s.clientFactory = func(string) *githubClient { return client }
	s.tokenDeps = &tokenPolicyDeps{}
	var completeAt time.Time
	for i, want := range []string{"complete", "partial", "failed", "failed"} {
		round.Store(int32(i))
		report, err := s.SyncNow(t.Context())
		if i < 3 && err != nil {
			t.Fatal(err)
		}
		if i == 3 && err == nil {
			t.Fatal("incomplete list was accepted")
		}
		got, _ := s.GetSnapshot()
		if got.LastSyncStatus != want || report.Run.Coverage != want || got.LastSyncRun == nil || !got.LastSyncRun.EndedAt.Equal(report.Run.EndedAt) {
			t.Errorf("round %d has inconsistent outcome: report=%+v snapshot=%+v", i, report.Run, got.LastSyncRun)
		}
		if s.state.Projects[0].Readme != "# Known content" {
			t.Error("stored README was lost")
		}
		if i == 0 {
			completeAt = report.Run.EndedAt
			if completeAt.IsZero() || report.Run.VerifiedFields != 4 {
				t.Fatal(report.Run)
			}
		} else if !report.SyncedAt.IsZero() || !s.state.SyncedAt.Equal(completeAt) || got.LastSync != completeAt.Format(time.RFC3339Nano) {
			t.Fatal("a failed or partial attempt advanced the complete-sync timestamp")
		}
		if i == 1 && (report.Run.VerifiedFields != 3 || report.Run.FailedFields != 1 || report.Run.Updated != 0) {
			t.Fatal(report.Run)
		}
		if i == 2 && (report.Run.VerifiedFields != 0 || report.Run.FailedFields != 4 || report.Run.Updated != 0) {
			t.Fatal(report.Run)
		}
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, _, err := decodeWorkspace(data)
	if err != nil {
		t.Fatal(err)
	}
	status, recent, last := reopened.syncSummary()
	if status != syncFailed || recent == nil || last != completeAt.Format(time.RFC3339Nano) {
		t.Fatalf("restart lost the two sync clocks: %s, %v, %s", status, recent, last)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report, err := s.SyncNow(ctx)
	if !errors.Is(err, context.Canceled) || report.Run.Coverage != syncCancelled {
		t.Fatalf("cancel result = %+v, %v", report, err)
	}
	if dataAfter, err := os.ReadFile(s.path); err != nil || !bytes.Equal(dataAfter, data) {
		t.Fatal("cancelled attempt changed the workspace")
	}
}

func TestAF1LegacyDemoEditsAreArchivedButPortableProjectsAreNotInferred(t *testing.T) {
	seed, err := stateFromSeed()
	if err != nil {
		t.Fatal(err)
	}
	seed.ExamplesClassified = false
	for _, p := range seed.Projects {
		p.Example = false
	}
	seed.Projects[0].Notes, seed.Projects[0].Pinned = "a handwritten note", true
	portable, err := encodeWorkspaceExport(seed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	imported, err := decodeWorkspaceExport(portable)
	if err != nil {
		t.Fatal(err)
	}
	if imported.exampleMode() || imported.Projects[0].Example {
		t.Fatal("import invented example provenance")
	}
	dir := t.TempDir()
	if err := saveState(filepath.Join(dir, "vibedeck.json"), seed); err != nil {
		t.Fatal(err)
	}
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	if !s.state.exampleMode() {
		t.Fatal("locally written older examples were not recognized")
	}
	var fail atomic.Bool
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			if fail.Load() {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	fail.Store(true)
	if _, err := s.runSync(t.Context(), client, "example", true, false); err == nil || !s.state.exampleMode() {
		t.Fatal("failed list exited example mode")
	}
	fail.Store(false)
	if _, err := s.runSync(t.Context(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	if err := s.closeWorkspace(); err != nil {
		t.Fatal(err)
	}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSnapshot()
	if err != nil || got.ExampleMode || len(got.Projects) != 0 || got.ArchivedExamples != 1 ||
		s.state.ExampleArchive[0].Notes != "a handwritten note" || !s.state.ExampleArchive[0].Pinned {
		t.Fatalf("manual example changes were lost or mixed into real projects: %+v, %v", got, err)
	}
}

func TestAF1RestartRetainsRepositoriesWithProofBoundToScope(t *testing.T) {
	cases := []struct {
		name         string
		token        string
		secondToken  string // non-empty: the second round uses a different credential
		includeForks bool
		wantMissing  bool
	}{
		{name: "same confirmed public scope", includeForks: true, wantMissing: true},
		{name: "changed fork scope"},
		// The authenticated list proof is persisted (as a salted digest only),
		// so the same credential still proves an omission after a restart.
		{name: "same authenticated credential", token: "synthetic-restart-token", includeForks: true, wantMissing: true},
		// A different credential is not the same list scope and must not
		// produce a false positive.
		{name: "rotated authenticated credential", token: "synthetic-restart-token", secondToken: "synthetic-other-token", includeForks: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var omitted atomic.Bool
			dir := t.TempDir()
			handler := func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users/example", "/user":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/users/example/repos", "/user/repos":
					if omitted.Load() {
						fmt.Fprint(w, `[]`)
						return
					}
					fmt.Fprint(w, `[{"id":11,"name":"repo","full_name":"example/repo"}]`)
				case "/repos/example/repo/readme":
					fmt.Fprint(w, "# Kept contents")
				case "/repos/example/repo/languages":
					fmt.Fprint(w, `{}`)
				case "/repos/example/repo/commits", "/repos/example/repo/releases":
					fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}
			client := testGitHubClient(t, tc.token, handler)
			previous := &Service{}
			if err := previous.openWorkspaceLocked(dir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = previous.closeWorkspace() })
			first, err := previous.runSync(t.Context(), client, "example", true, tc.token != "")
			if err != nil || !first.Run.Complete {
				t.Fatalf("first round: %+v, %v", first.Run, err)
			}
			if err := previous.closeWorkspace(); err != nil {
				t.Fatal(err)
			}
			reopened := &Service{}
			if err := reopened.openWorkspaceLocked(dir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = reopened.closeWorkspace() })
			omitted.Store(true)
			secondClient := client
			secondToken := tc.token
			if tc.secondToken != "" {
				secondToken = tc.secondToken
				secondClient = testGitHubClient(t, secondToken, handler)
			}
			report, err := reopened.runSync(t.Context(), secondClient, "example", tc.includeForks, secondToken != "")
			if err != nil || report.Removed != 0 {
				t.Fatalf("second round: %+v, %v", report.Run, err)
			}
			projects := reopened.state.Projects
			if len(projects) != 1 || projects[0].ID != 11 || projects[0].Readme != "# Kept contents" {
				t.Fatal("repo omission removed or rewrote retained content")
			}
			missing := len(report.WarningDetails) == 1 && report.WarningDetails[0].Endpoint == "list" && report.WarningDetails[0].RepoID == 11
			if missing != tc.wantMissing || (projects[0].Fields.Repo.Quality == QualityStale) != tc.wantMissing {
				t.Fatalf("incorrect missing evidence for scope: warning=%v quality=%s", report.Warnings, projects[0].Fields.Repo.Quality)
			}
			if projects[0].isRemoteMissing() != tc.wantMissing {
				t.Fatalf("remoteMissing projection = %v, want %v", projects[0].isRemoteMissing(), tc.wantMissing)
			}
		})
	}
}
