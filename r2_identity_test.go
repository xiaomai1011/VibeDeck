package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestR2LegacyIdentityMigrationAndReopen(t *testing.T) {
	for _, tc := range []struct {
		name, target, login, wantTarget, wantLogin, wantState string
		hint                                                  bool
	}{
		{"settings-only", "alice", "", "alice", "alice", "legacy-confirmable", true},
		{"login-only", "", "alice", "alice", "alice", "legacy-confirmable", false},
		{"empty", "", "", "", "", "legacy-unknown", false},
		{"matching", "alice", "Alice", "alice", "Alice", "legacy-confirmable", false},
		{"contradictory-target", "other", "alice", "other", "alice", "legacy-recoverable", false},
		{"no-corroborating-owner", "other", "other", "other", "other", "legacy-unknown", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "vibedeck.json")
			legacy := fmt.Appendf(nil, `{"version":1,"user":{"login":%q},"settings":{"username":%q},"projects":[{"id":12,"name":"old","fullName":"alice/old","notes":"mine"}]}`, tc.login, tc.target)
			if err := os.WriteFile(path, legacy, 0600); err != nil {
				t.Fatal(err)
			}
			for round := 0; round < 2; round++ {
				store := openJSONStore(dir, false)
				state, err := store.Load(t.Context())
				if closeErr := store.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					t.Fatal(err)
				}
				if state.Settings.Username != tc.wantTarget || state.User.Login != tc.wantLogin || state.LegacyLoginFromSettings != tc.hint || state.AccountID != 0 || state.githubIdentity().state != tc.wantState || state.Projects[0].Notes != "mine" {
					t.Fatalf("round %d: target=%q local hint=%q source=%v identity=%+v", round, state.Settings.Username, state.User.Login, state.LegacyLoginFromSettings, state.githubIdentity())
				}
			}
			backups, err := filepath.Glob(path + ".v1.bak-*")
			if err != nil || len(backups) != 1 {
				t.Fatalf("expected one migration backup, found %d: %v", len(backups), err)
			}
			if raw, err := os.ReadFile(backups[0]); err != nil || string(raw) != string(legacy) {
				t.Fatal("old workspace bytes were not backed up intact")
			}
		})
	}
}

func TestR2LegacyUsernameRecovery(t *testing.T) {
	for _, oldTarget := range []string{"alice", "detached"} {
		t.Run(oldTarget, func(t *testing.T) {
			var calls atomic.Int32
			var login atomic.Value
			login.Store("wrong")
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/users/alice" {
					t.Errorf("unexpected account path %s", r.URL.Path)
				}
				fmt.Fprintf(w, `{"id":81,"login":%q,"name":"Verified fixture"}`, login.Load().(string))
			})
			s := openR2Workspace(t, &appState{Version: dataVersion, AccountID: 0, User: UserProfile{Login: "alice"},
				Settings: Settings{Username: oldTarget}, Projects: []*Project{{ID: 12, Name: "old", FullName: "alice/old", Stage: StageBuilding, Notes: "mine"}}}, client)
			before, _ := os.ReadFile(s.path)
			if _, err := s.SaveSettings(SettingsInput{Username: "other"}); !errors.Is(err, errLegacyUsernameChange) {
				t.Fatalf("unverified target change: %v", err)
			}
			after, _ := os.ReadFile(s.path)
			if calls.Load() != 0 || string(before) != string(after) || s.state.User.Login != "alice" || s.state.Settings.Username != oldTarget {
				t.Fatal("a rejected setting changed ownership evidence or made a network request")
			}
			view, err := s.SaveSettings(SettingsInput{Username: "alice"})
			if err != nil || view.AccountState != "legacy-confirmable" || view.AccountLogin != "alice" || calls.Load() != 0 {
				t.Fatalf("recovering old target produced %+v, %v", view, err)
			}
			if _, err := s.SaveSettings(SettingsInput{Username: "alice", ConfirmLegacyOwner: true}); !errors.Is(err, errGitHubLoginMismatch) || s.state.AccountID != 0 {
				t.Fatalf("wrong profile bound: %v", err)
			}
			login.Store("alice")
			view, err = s.SaveSettings(SettingsInput{Username: "alice", ConfirmLegacyOwner: true})
			if err != nil || view.AccountState != "bound" || s.state.AccountID != 81 || s.state.Projects[0].Notes != "mine" {
				t.Fatalf("verified confirmation failed: %v", err)
			}
		})
	}
}

func TestR2IdentityProjectionAndImportReconfirmation(t *testing.T) {
	s := openR2Workspace(t, nil, nil)
	if s.state.Settings.Username != "" || s.state.AccountID != 0 || s.state.githubIdentity().state != "unbound" {
		t.Fatal("fresh demo leaked a fictional identity into the sync target")
	}
	if _, err := s.SaveSettings(SettingsInput{Username: "example"}); err != nil {
		t.Fatal(err)
	}
	view, err := s.GetSnapshot()
	if err != nil || view.User.Login != "" || view.Settings.Username != "example" || view.Settings.AccountState != "unbound" || !view.ExampleMode {
		t.Fatal("a configured target was represented as a live profile")
	}

	portable := &appState{Version: dataVersion, AccountID: 77, User: UserProfile{Login: "example"}, Settings: Settings{Username: "example"}}
	bytes, err := encodeWorkspaceExport(portable, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	imported, err := decodeWorkspaceExport(bytes)
	if err != nil || imported.githubIdentity().state != "import-pending" || imported.AccountID != 77 {
		t.Fatalf("import cannot discard the stable ID or claim it was verified: %v", err)
	}
	imported.CredentialSelection = disconnectedCredential
	var id atomic.Int32
	id.Store(78)
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"id":%d,"login":"example"}`, id.Load()) })
	owner := openR2Workspace(t, imported, client)
	if owner.state.githubIdentity().state != "import-pending" {
		t.Fatal("pending import identity lost at open")
	}
	if _, err := owner.SaveSettings(SettingsInput{Username: "example", ConfirmLegacyOwner: true}); !errors.Is(err, errGitHubIdentityMismatch) {
		t.Fatalf("different account with same login was accepted: %v", err)
	}
	id.Store(77)
	view2, err := owner.SaveSettings(SettingsInput{Username: "example", ConfirmLegacyOwner: true})
	if err != nil || view2.AccountState != "bound" || owner.state.ImportedIdentityPending {
		t.Fatalf("correct imported identity not confirmed: %v", err)
	}
}

func TestR2HistoricalReviewIsAtomicAndArchivesOnCompleteEmptySync(t *testing.T) {
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/alice":
			fmt.Fprint(w, `{"id":81,"login":"alice"}`)
		case "/users/alice/repos":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected mock path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	project := &Project{ID: 12, Name: "local", FullName: "alice/local", Stage: StageMaintaining,
		Tags: []string{"edited"}, Notes: "my note", NextStep: "my next step", Pinned: true, Readme: "# My offline fixture", HistoricalExample: historicalExamplePending}
	s := openR2Workspace(t, &appState{Version: dataVersion, ExampleReviewVersion: exampleReviewVersion, ExamplesClassified: true,
		User: UserProfile{Login: "alice"}, Settings: Settings{Username: "alice"}, SyncedAt: time.Now(), SyncStatus: "ok", Projects: []*Project{project}}, client)
	snap, _ := s.GetSnapshot()
	if len(snap.ExampleReviews) != 1 || len(snap.Projects) != 0 || snap.Stats.Total != 0 || snap.Settings.AccountState != "historical-review" {
		t.Fatal("pending record was hidden without a review path or counted as real")
	}
	if _, err := s.SyncNow(t.Context()); !errors.Is(err, errHistoricalReview) {
		t.Fatalf("sync didn't wait for review: %v", err)
	}
	if err := s.ResolveHistoricalExample(12, false); err != nil {
		t.Fatal(err)
	}
	if s.state.githubIdentity().state != "unbound" || !s.state.exampleMode() {
		t.Fatal("confirmed example is not a real owner claim")
	}
	run, err := s.SyncNow(t.Context())
	if err != nil || run.Run.Coverage != syncComplete || len(s.state.Projects) != 0 || len(s.state.ExampleArchive) != 1 {
		t.Fatalf("empty account did not commit archive and exit example mode: %v", err)
	}
	data, err := encodeWorkspaceExport(s.state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	archive, err := decodeWorkspaceExport(data)
	if err != nil || len(archive.ExampleArchive) != 1 {
		t.Fatalf("archive not portable: %v", err)
	}
	saved := archive.ExampleArchive[0]
	if saved.Notes != project.Notes || saved.NextStep != project.NextStep || saved.Readme != project.Readme || !saved.Pinned || saved.Stage != project.Stage || strings.Join(saved.Tags, ",") != strings.Join(project.Tags, ",") {
		t.Fatal("archived manual or README information was lost")
	}
}

func openR2Workspace(t *testing.T, initial *appState, client *githubClient) *Service {
	t.Helper()
	dir := t.TempDir()
	if initial != nil {
		if err := saveState(filepath.Join(dir, "vibedeck.json"), initial); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{tokenDeps: &tokenPolicyDeps{}, clientFactory: func(token string) *githubClient {
		if client == nil {
			t.Error("unexpected GitHub client use")
			return testGitHubClient(t, token, http.NotFound)
		}
		copy := *client
		copy.token = token
		return &copy
	}}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	return s
}
