package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSyncReadme404UsesProjectNoticeWhenRepositoryIsReadable(t *testing.T) {
	var round atomic.Int32
	client := testGitHubClient(t, "synthetic-contents-token", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/user/repos":
			fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo","default_branch":"main","private":true}]`)
		case "/repos/example/repo/readme":
			switch round.Load() {
			case 0, 4:
				fmt.Fprint(w, "# Last verified README")
			case 2:
				w.WriteHeader(http.StatusForbidden)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "/repos/example/repo/contents":
			// A token without Contents permission cannot confirm absence.
			w.WriteHeader(http.StatusForbidden)
		case "/repos/example/repo/commits":
			switch round.Load() {
			case 1:
				if r.Header.Get("If-None-Match") != `"commits"` {
					t.Error("expected commit proof on the second round")
				}
				w.WriteHeader(http.StatusNotModified)
			case 3:
				w.WriteHeader(http.StatusForbidden)
			default:
				w.Header().Set("ETag", `"commits"`)
				fmt.Fprint(w, `[{"sha":"deadbeef","commit":{"message":"fixture"}}]`)
			}
		case "/repos/example/repo/languages":
			fmt.Fprint(w, `{"Go":42}`)
		case "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	s := testSyncService(t)
	for i, scenario := range []struct {
		globalWarnings int
		projectNotice  bool
		complete       bool
	}{
		{0, false, true},
		{0, true, false},
		{1, false, false},
		{2, true, false},
		{0, false, true},
	} {
		round.Store(int32(i))
		report, err := s.runSync(t.Context(), client, "example", true, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Warnings) != scenario.globalWarnings || s.lastRun.Complete != scenario.complete || (s.state.SyncError != "") != (scenario.globalWarnings > 0) {
			t.Fatalf("round %d warning count %d complete %v error %q", i, len(report.Warnings), s.lastRun.Complete, s.state.SyncError)
		}
		project, err := s.GetProject(1)
		if err != nil {
			t.Fatal(err)
		}
		stored := s.state.Projects[0]
		if (project.ReadmeNotice != "") != scenario.projectNotice || !strings.Contains(project.ReadmeHTML, "Last verified README") || stored.Readme != "# Last verified README" {
			t.Fatalf("round %d lost README or has an incorrect notice", i)
		}
		if (stored.Fields.Readme.Quality == QualityConfirmed) != scenario.complete {
			t.Fatalf("round %d README quality %s", i, stored.Fields.Readme.Quality)
		}
	}
}

func TestSyncUnauthorizedKeepsCredentialAndExcludesItFromOutput(t *testing.T) {
	const token = "github_pat_synthetic_auth_probe"
	var reject atomic.Bool
	var listRequests atomic.Int32
	client := testGitHubClient(t, token, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("expected the synthetic saved credential")
			}
			if reject.Load() {
				http.Error(w, "Authorization: Bearer "+token, http.StatusUnauthorized)
				return
			}
			w.Header().Set("X-OAuth-Scopes", "repo")
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/user/repos":
			listRequests.Add(1)
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	s := testSyncService(t)
	s.tokenDeps = &tokenPolicyDeps{LoadKeychain: func() ([]byte, error) { return []byte(token), nil }}
	s.clientFactory = func(string) *githubClient { return client }
	if _, err := s.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	view := s.settingsViewLocked()
	if !view.TokenValid || view.TokenInvalid || !view.TokenSaved || view.TokenWarning == "" {
		t.Fatalf("invalid initial settings status: %+v", view)
	}
	lastSync := s.state.SyncedAt
	reject.Store(true)
	_, err := s.SyncNow(t.Context())
	if !isTokenUnauthorized(err) || listRequests.Load() != 1 || s.state.SyncedAt != lastSync {
		t.Fatalf("401 did not abort before repository requests: %v", err)
	}
	view = s.settingsViewLocked()
	if !view.TokenInvalid || view.TokenValid || !view.TokenSaved || s.token.Token != token {
		t.Fatal("401 must invalidate without clearing the saved credential")
	}
	if info := s.TestConnection("example", ""); !info.HasToken || info.TokenValid || info.Login != "" || strings.Contains(info.Message, token) {
		t.Fatalf("bad connection-test error view: %+v", info)
	}
	settings, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	export, err := encodeWorkspaceExport(s.state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{string(settings), string(disk), string(export), s.state.SyncError} {
		if strings.Contains(output, token) || strings.Contains(output, "Bearer ") || strings.Contains(output, `"token":`) {
			t.Fatal("a credential escaped its runtime-only storage")
		}
	}
	reject.Store(false)
	if _, err := s.SyncNow(t.Context()); err != nil || s.token.invalid || !s.token.verified {
		t.Fatalf("successful sync did not recover token status: %v", err)
	}
}

func TestRevokingGenericTokenConsentCancelsInFlightSync(t *testing.T) {
	const token = "synthetic-external-token"
	var genericReads atomic.Int32
	privateStarted := make(chan struct{})
	publicReads := atomic.Int32{}
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("mock private request arrived without opted-in credential")
			}
			close(privateStarted)
			<-r.Context().Done()
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			if r.Header.Get("Authorization") != "" {
				t.Error("public request unexpectedly sent a token")
			}
			publicReads.Add(1)
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	s := testSyncService(t)
	s.tokenDeps = &tokenPolicyDeps{
		ReadEnv: func(name string) string {
			if name == tokenSourceGitHubEnv {
				genericReads.Add(1)
				return token
			}
			return ""
		},
		EnvPresent: func(name string) bool { return name == tokenSourceGitHubEnv },
	}
	s.clientFactory = func(token string) *githubClient {
		copy := *client
		copy.token = token
		return &copy
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := s.SyncNow(ctx); err != nil || genericReads.Load() != 0 || s.settingsViewLocked().TokenConsentSource != "GITHUB_TOKEN" {
		t.Fatalf("anonymous sync or consent hint failed: %v", err)
	}
	previousStatus, previousRun, previousClock := s.state.SyncStatus, s.lastRun, s.state.SyncedAt
	if previousStatus != syncComplete {
		t.Fatalf("anonymous baseline was not complete: %s", previousStatus)
	}
	allow, deny := true, false
	settings := SettingsInput{Username: "example", IncludeForks: true, AllowExternalToken: &allow}
	if view, err := s.SaveSettings(settings); err != nil || !view.TokenExternal || view.TokenSaved {
		t.Fatalf("external source projection failed: %+v, %v", view, err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.SyncNow(ctx)
		result <- err
	}()
	select {
	case <-privateStarted:
	case <-ctx.Done():
		t.Fatal("private mock request did not start")
	}
	settings.AllowExternalToken = &deny
	if view, err := s.SaveSettings(settings); err != nil || view.TokenExternal || view.TokenHint != "" || view.AllowExternalToken {
		t.Fatalf("consent was not revoked: %+v, %v", view, err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, errSyncScopeChanged) {
			t.Fatalf("in-flight sync returned %v", err)
		}
	case <-ctx.Done():
		t.Fatal("revocation did not stop the request")
	}
	if s.state.SyncStatus != previousStatus || s.lastRun != previousRun || !s.state.SyncedAt.Equal(previousClock) || s.state.SyncError != "" {
		t.Fatal("canceled sync changed the previous sync result or clock")
	}
	readsAfterRevoke := genericReads.Load()
	if _, err := s.SyncNow(ctx); err != nil || genericReads.Load() != readsAfterRevoke || publicReads.Load() != 2 {
		t.Fatalf("public sync after revocation failed: %v", err)
	}
}
