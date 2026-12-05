package deck

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestSanitizeSyncInterval(t *testing.T) {
	for _, minutes := range []int{0, 15, 30, 60, 180} {
		if got := sanitizeSyncInterval(minutes); got != minutes {
			t.Errorf("sanitizeSyncInterval(%d) = %d", minutes, got)
		}
	}
	for _, minutes := range []int{-15, 1, 16, 45, 181} {
		if got := sanitizeSyncInterval(minutes); got != 0 {
			t.Errorf("sanitizeSyncInterval(%d) = %d, want 0", minutes, got)
		}
	}
}

func TestSaveSettingsPersistsSyncScopeAndSchedule(t *testing.T) {
	s := testSyncService(t)
	s.state.PublicListProof = &publicRepoListProof{UserID: 81}
	s.state.AuthListProof = &authRepoListProof{UserID: 81}
	s.etags = etagCache{}
	generation := s.cacheGeneration
	minutes, includeOrg := 30, true
	in := SettingsInput{Username: "example", IncludeForks: true, SyncIntervalMinutes: &minutes, IncludeOrgRepos: &includeOrg}
	view, err := s.SaveSettings(in)
	if err != nil || view.SyncIntervalMinutes != 30 || !view.IncludeOrgRepos {
		t.Fatalf("SaveSettings: %+v, %v", view, err)
	}
	if s.state.PublicListProof != nil || s.state.AuthListProof != nil || s.etags != nil || s.cacheGeneration == generation {
		t.Fatal("changing affiliation did not invalidate the repository evidence")
	}
	in.SyncIntervalMinutes, in.IncludeOrgRepos = nil, nil
	if _, err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.store.Load(t.Context())
	if err != nil || loaded.Settings.SyncIntervalMinutes != 30 || !loaded.Settings.IncludeOrgRepos {
		t.Fatalf("optional settings were not preserved: %+v, %v", loaded, err)
	}
	export, err := encodeWorkspaceExport(loaded, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	portable, err := decodeWorkspaceExport(export)
	if err != nil || portable.Settings.SyncIntervalMinutes != 0 || !portable.Settings.IncludeOrgRepos {
		t.Fatalf("export should keep scope and drop schedule: %+v, %v", portable, err)
	}
	invalid := 45
	in.SyncIntervalMinutes = &invalid
	if view, err := s.SaveSettings(in); err != nil || view.SyncIntervalMinutes != 0 || !view.IncludeOrgRepos {
		t.Fatalf("invalid interval should disable the schedule: %+v, %v", view, err)
	}
}

func TestAutoSyncScheduler(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := testSyncService(t)
		t.Cleanup(func() { _ = s.closeWorkspace() })
		s.autoSyncAllowed = func() bool { return true }
		s.syncTickerDuration = func(int) time.Duration { return time.Second }
		var lists int
		s.clientFactory = func(string) *githubClient {
			client := newGitHubClient("")
			client.http.Transport = schedulerTransport(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users/example":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/users/example/repos":
					lists++
					w.Header().Set("ETag", `"repos"`)
					if lists > 1 {
						if r.Header.Get("If-None-Match") != `"repos"` {
							t.Error("scheduled sync did not revalidate the cached list")
						}
						w.WriteHeader(http.StatusNotModified)
						return
					}
					fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			return client
		}
		setInterval := func(minutes int) {
			t.Helper()
			if _, err := s.SaveSettings(SettingsInput{Username: "example", IncludeForks: true, SyncIntervalMinutes: &minutes}); err != nil {
				t.Fatal(err)
			}
		}
		advance := func(want int) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			if lists != want {
				t.Fatalf("repository lists = %d, want %d", lists, want)
			}
		}
		setInterval(15)
		advance(1)
		s.syncing.Store(true)
		advance(1)
		s.syncing.Store(false)
		advance(2)
		if s.lastRun.Coverage != syncComplete {
			t.Fatalf("scheduled sync did not complete: %+v", s.lastRun)
		}
		setInterval(0)
		advance(2)
		setInterval(15)
		if err := s.closeWorkspace(); err != nil {
			t.Fatal(err)
		}
		advance(2)
	})
}

func TestDisablingAutoSyncCancelsInflightRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := testSyncService(t)
		t.Cleanup(func() { _ = s.closeWorkspace() })
		s.autoSyncAllowed = func() bool { return true }
		s.syncTickerDuration = func(int) time.Duration { return time.Second }
		started, cancelled := make(chan struct{}), make(chan struct{})
		s.clientFactory = func(string) *githubClient {
			client := newGitHubClient("")
			client.http.Transport = schedulerTransport(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				<-r.Context().Done()
				close(cancelled)
				w.WriteHeader(http.StatusServiceUnavailable)
			})
			return client
		}
		minutes := 15
		in := SettingsInput{Username: "example", IncludeForks: true, SyncIntervalMinutes: &minutes}
		if _, err := s.SaveSettings(in); err != nil {
			t.Fatal(err)
		}
		<-started
		minutes = 0
		if _, err := s.SaveSettings(in); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case <-cancelled:
		default:
			t.Fatal("scheduled request was not cancelled")
		}
		if s.syncing.Load() || len(s.state.SyncRuns) != 0 {
			t.Fatal("cancelled sync stayed active or committed a run")
		}
	})
}

// An in-memory HTTP transport keeps the scheduler test entirely on the fake clock.
type schedulerTransport http.HandlerFunc

func (transport schedulerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport(recorder, req)
	return recorder.Result(), nil
}

func TestAutoSyncSchedulerRequiresLiveWritableWorkspace(t *testing.T) {
	for _, name := range []string{"example", "read-only", "offline", "empty username", "unsupported host"} {
		t.Run(name, func(t *testing.T) {
			s := testSyncService(t)
			s.state.Settings.SyncIntervalMinutes = 15
			s.autoSyncAllowed = func() bool { return name != "unsupported host" }
			switch name {
			case "example":
				s.state.Projects = []*Project{{Example: true}}
			case "read-only":
				s.workspace.readOnly = ErrReadOnly
			case "offline":
				s.isolatedPreview = true
			case "empty username":
				s.state.Settings.Username = " "
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			defer s.cancelAutoSyncLocked()
			s.rescheduleAutoSyncLocked()
			if s.syncScheduleCancel != nil {
				t.Fatal("ineligible workspace started a scheduler")
			}
		})
	}
}

func TestListReposAffiliation(t *testing.T) {
	for _, tc := range []struct {
		name, token, path, affiliation string
		includeOrg                     bool
	}{
		{"owned", "synthetic", "/user/repos", "owner", false},
		{"expanded", "synthetic", "/user/repos", "owner,collaborator,organization_member", true},
		{"anonymous", "", "/users/example/repos", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testGitHubClient(t, tc.token, func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("affiliation"); r.URL.Path != tc.path || got != tc.affiliation {
					t.Errorf("unexpected repository list URL: %s", r.URL)
				}
				fmt.Fprint(w, `[]`)
			})
			if _, err := client.listRepos(t.Context(), "example", tc.includeOrg); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSyncOrgReposDoesNotMarkReposMissingAfterScopeChange(t *testing.T) {
	client := testGitHubClient(t, "synthetic", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/user/repos":
			if r.URL.Query().Get("affiliation") == "owner" {
				fmt.Fprint(w, `[]`)
				return
			}
			fmt.Fprint(w, `[{"id":11,"name":"repo","full_name":"org/repo","private":true,"owner":{"id":82}}]`)
		case "/repos/org/repo/readme":
			fmt.Fprint(w, "# Organization repo")
		case "/repos/org/repo/languages":
			fmt.Fprint(w, `{}`)
		case "/repos/org/repo/commits", "/repos/org/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s := testSyncService(t)
	includeOrg := true
	in := SettingsInput{Username: "example", IncludeForks: true, IncludeOrgRepos: &includeOrg}
	if _, err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	if report, err := s.runSync(t.Context(), client, "example", true, true); err != nil || !report.Run.Complete {
		t.Fatalf("expanded sync: %+v, %v", report.Run, err)
	}
	proof := s.state.AuthListProof
	if len(s.state.Projects) != 1 || !s.state.Projects[0].Private || proof == nil || !proof.IncludeOrgRepos ||
		proof.matches(81, true, false, proof.CredentialDigest) {
		t.Fatalf("expanded result or proof is incorrect: %+v, %+v", s.state.Projects, proof)
	}
	includeOrg = false
	if _, err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.runSync(t.Context(), client, "example", true, true); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Projects) != 1 || s.state.Projects[0].isRemoteMissing() {
		t.Fatalf("narrowing the scope inferred a missing repository: %+v", s.state.Projects)
	}
}
