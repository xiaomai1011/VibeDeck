package deck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestA3FieldEvidence(t *testing.T) {
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	after := now.Add(time.Hour)
	var empty FieldState
	first := empty.observe(FetchMeta{Status: FetchOK, HTTPStatus: 200, FetchedAt: now}, after)
	verified := first.observe(FetchMeta{Status: FetchNotModified, HTTPStatus: 304, CacheVerified: true}, after)
	if verified.Quality != QualityConfirmed || verified.LastSuccessAt != now || verified.LastAttemptAt != after || verified.LastVerifiedAt != after {
		t.Fatalf("304 overwrote success or failed to verify: %+v", verified)
	}
	for _, status := range []FetchStatus{FetchNotModified, FetchForbidden, FetchUnavailable, FetchRateLimited, FetchTransientError} {
		failed := verified.observe(FetchMeta{Status: status, RequestID: "secret\nhttps://example.com"}, after.Add(time.Hour))
		if failed.Quality != QualityStale || failed.LastSuccessAt != now || failed.LastVerifiedAt != after || failed.RequestID != "" || failed.Message == "" {
			t.Fatalf("failure %s replaced evidence: %+v", status, failed)
		}
		if got := empty.observe(FetchMeta{Status: status}, after); got.Quality != QualityUnknown || !got.LastVerifiedAt.IsZero() {
			t.Fatalf("failure %s manufactured evidence: %+v", status, got)
		}
	}
	if cleared := verified.observe(FetchMeta{Status: FetchAbsentConfirmed}, after.Add(time.Hour)); cleared.Quality != QualityConfirmed || cleared.LastSuccessAt != now || !cleared.LastVerifiedAt.After(after) {
		t.Fatalf("confirmed absence has incorrect evidence: %+v", cleared)
	}
}

func TestA3MergeAppliesOnlyTheConfirmedEmptyField(t *testing.T) {
	now := time.Now()
	old := &Project{ID: 1, Readme: "old", Commits: []Commit{{SHA: "a"}}, Activity: []int{1}, Releases: []Release{{Tag: "v1"}}, Languages: map[string]int64{"Go": 10}, Notes: "keep", Tags: []string{}, NextStep: "next", Stage: StagePaused, Pinned: true}
	meta := FetchMeta{Status: FetchOK, HTTPStatus: 200}
	repo := ghRepo{ID: 1, Name: "repo", FullName: "example/repo"}
	p := mergeProject(repo, meta, repoDetail{readme: FetchResult[string]{Meta: FetchMeta{Status: FetchAbsentConfirmed}}, history: FetchResult[commitHistory]{Meta: FetchMeta{Status: FetchEmptyConfirmed}}}, old, now)
	if p.Readme != "" || p.Commits == nil || len(p.Commits) != 0 || hasActivity(p.Activity) || len(p.Releases) != 1 || p.Languages["Go"] != 10 || p.Notes != "keep" || p.Tags == nil || len(p.Tags) != 0 || p.NextStep != "next" || p.Stage != StagePaused || !p.Pinned {
		t.Fatalf("merge did not isolate the cleared fields: %+v", p)
	}
	if p.Fields.Readme.Quality != QualityConfirmed || p.Fields.Commits.Quality != QualityConfirmed || p.Fields.Releases.Quality != QualityStale || p.Fields.Languages.Quality != QualityStale || old.Readme != "old" || len(old.Commits) != 1 {
		t.Fatalf("quality or input unexpectedly changed: old=%+v fields=%+v", old, p.Fields)
	}
}

func TestA3PartialSyncAndReload(t *testing.T) {
	var phase atomic.Int32
	readme := strings.Repeat("documentation ", 20)
	client := testGitHubClient(t, "synthetic-test-token", func(w http.ResponseWriter, r *http.Request) {
		current := phase.Load()
		switch {
		case r.URL.Path == "/user":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case r.URL.Path == "/user/repos":
			switch current {
			case 0:
				fmt.Fprint(w, `[{"id":1,"name":"first","full_name":"example/first"}]`)
			case 1:
				fmt.Fprint(w, `[{"id":1,"name":"first","full_name":"example/first"},{"id":2,"name":"second","full_name":"example/second"}]`)
			default:
				fmt.Fprint(w, `[{"id":2,"name":"second","full_name":"example/second"}]`)
			}
		case strings.HasSuffix(r.URL.Path, "/languages"):
			fmt.Fprint(w, `{}`)
		case strings.HasSuffix(r.URL.Path, "/readme") && current == 0:
			fmt.Fprint(w, readme)
		case strings.HasSuffix(r.URL.Path, "/readme"), strings.HasSuffix(r.URL.Path, "/commits") && current > 0:
			w.Header().Set("X-GitHub-Request-Id", "1234:ABCD:1234AB:ABCD12:1234ABCD")
			w.WriteHeader(500)
			fmt.Fprint(w, "DO-NOT-LEAK-SERVER-BODY")
		default:
			fmt.Fprint(w, `[]`)
		}
	})
	s := testSyncService(t)
	if _, err := s.runSync(context.Background(), client, "example", true, true); err != nil {
		t.Fatal(err)
	}
	prior := s.findLocked(1)
	if prior == nil || prior.Readme != readme || prior.Fields.Readme.Quality != QualityConfirmed || prior.Commits == nil {
		t.Fatalf("unexpected first round: %+v", prior)
	}
	phase.Store(1)
	report, err := s.runSync(context.Background(), client, "example", true, true)
	if err != nil {
		t.Fatal(err)
	}
	first, second := s.findLocked(1), s.findLocked(2)
	if first.Readme != readme || first.Fields.Readme.Quality != QualityStale || first.Health < prior.Health || first.Commits == nil || first.Fields.Commits.Quality != QualityStale || first.Fields.Readme.LastVerifiedAt != prior.Fields.Readme.LastVerifiedAt {
		t.Fatalf("old field lost after transient failure: %+v", first)
	}
	if second.Readme != "" || second.Fields.Readme.Quality != QualityUnknown || second.Commits != nil || second.Activity != nil || second.Releases == nil {
		t.Fatalf("failure fabricated empty values: %+v", second)
	}
	if len(report.WarningDetails) != 4 || len(report.Warnings) != 4 || report.WarningDetails[0].Endpoint != "README" || report.WarningDetails[0].RequestID == "" || strings.Contains(strings.Join(report.Warnings, " "), "DO-NOT-LEAK") {
		t.Fatalf("unexpected diagnostics: %+v", report)
	}
	store := openJSONStore(filepath.Dir(s.path), false)
	defer store.Close()
	loaded, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Projects[0].Commits == nil || loaded.Projects[1].Commits != nil || loaded.Projects[1].Activity != nil || loaded.Projects[1].Releases == nil || loaded.Projects[1].Fields.Readme.Quality != QualityUnknown {
		t.Fatalf("round-trip confused null and empty: %+v", loaded.Projects)
	}
	phase.Store(2)
	report, err = s.runSync(context.Background(), client, "example", true, true)
	if err != nil {
		t.Fatal(err)
	}
	if kept := s.findLocked(1); kept == nil || kept.Readme != readme || kept.Fields.Repo.FetchStatus != FetchUnavailable || kept.Fields.Repo.Quality != QualityStale || report.Removed != 0 {
		t.Fatalf("a list omission corrupted a retained repository: %+v", kept)
	}
}

func TestA3SaveFailureAndPreInit(t *testing.T) {
	var unset Service
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := unset.GetProject(1); err == nil {
				t.Error("pre-init GetProject succeeded")
			}
			if _, err := unset.SaveProjectMeta(ProjectMetaInput{ID: 1}); err == nil {
				t.Error("pre-init SaveProjectMeta succeeded")
			}
		})
	}
	wg.Wait()

	s := testSyncService(t)
	s.state.Projects = []*Project{{ID: 1, Stage: StageBuilding, Notes: "before"}}
	if err := saveState(s.path, s.state); err != nil {
		t.Fatal(err)
	}
	if err := s.openWorkspaceLocked(filepath.Dir(s.path)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	before, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	s.store.saveOps.rename = rejectFixtureWorkspaceRename
	old := s.state
	if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: 1, Stage: StagePaused, Notes: "after"}); !errors.Is(err, errFixtureWorkspaceRename) {
		t.Fatalf("expected replacement error, got %v", err)
	}
	after, err := os.ReadFile(s.path)
	if err != nil || !bytes.Equal(before, after) || s.state != old || s.state.Projects[0].Notes != "before" {
		t.Fatal("failed write changed committed state")
	}
}

func TestA3WarningBudget(t *testing.T) {
	var log roundWarnings
	for i := 1; i <= 30; i++ {
		log.add(SyncWarning{RepoID: int64(i), Endpoint: "commits", Status: FetchUnavailable})
	}
	if log.count != 30 || len(log.items) != 20 || len(log.text()) != 20 || log.items[19].RepoID != 20 {
		t.Fatalf("bad warning budget: %+v", log)
	}
}
