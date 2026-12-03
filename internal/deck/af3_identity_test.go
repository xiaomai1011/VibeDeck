package deck

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestAF3PreviouslySyncedWorkspaceRejectsOtherAccount(t *testing.T) {
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	if err := s.openWorkspaceLocked(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	var other, lists atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example", "/user":
			if other.Load() != 0 {
				fmt.Fprint(w, `{"id":82,"login":"other"}`)
				return
			}
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/other":
			fmt.Fprint(w, `{"id":82,"login":"other"}`)
		case "/users/example/repos", "/users/other/repos", "/user/repos":
			lists.Add(1)
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected mock request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	s.clientFactory = func(token string) *githubClient { copy := *client; copy.token = token; return &copy }
	if _, err := s.SaveSettings(SettingsInput{Username: "example", IncludeForks: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	other.Store(1)
	if _, err := s.SaveSettings(SettingsInput{Username: "other", IncludeForks: true}); err == nil {
		t.Error("a settings change silently gave a synced workspace another account")
	}
	if s.state.Settings.Username != "example" || s.state.User.Login != "example" || lists.Load() != 1 {
		t.Fatal("the verified workspace account or list scope changed")
	}
}

func TestAF3AmbiguousLegacyWorkspaceDoesNotFetchRepos(t *testing.T) {
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	dir := t.TempDir()
	fixture := &appState{Version: dataVersion, User: UserProfile{Login: "example"}, Settings: Settings{Username: "example"},
		Projects: []*Project{{ID: 24, Name: "held", FullName: "different/held", Stage: StageBuilding, Notes: "preserve this"}}}
	if err := saveState(dir+"/vibedeck.json", fixture); err != nil {
		t.Fatal(err)
	}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	var lists atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			lists.Add(1)
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected mock request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	s.clientFactory = func(string) *githubClient { return client }
	report, err := s.SyncNow(t.Context())
	if err == nil || report.Run.Coverage != syncFailed || lists.Load() != 0 {
		t.Errorf("legacy scope was not blocked: report=%+v requests=%d err=%v", report.Run, lists.Load(), err)
	}
	if len(s.state.Projects) != 1 || s.state.Projects[0].Notes != "preserve this" {
		t.Fatal(errors.New("legacy content was changed"))
	}
}
