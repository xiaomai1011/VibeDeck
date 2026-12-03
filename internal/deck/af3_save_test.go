package deck

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAF3CredentialReplacementAndRestart(t *testing.T) {
	const first, replacement, different = "synthetic-first-auth", "synthetic-next-auth", "synthetic-other-auth"
	dir := t.TempDir()
	values := map[string]string{}
	var failSlot bool
	deps := &tokenPolicyDeps{
		LoadSlot: func(key string) ([]byte, error) { return []byte(values[key]), nil },
		SaveSlot: func(key string, data []byte) error {
			values[key] = string(data)
			if failSlot {
				return errors.New("synthetic credential store failure")
			}
			return nil
		},
		DeleteSlot: func(key string) error { delete(values, key); return nil },
	}
	s := &Service{tokenDeps: deps}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	var renamed atomic.Bool
	var listReads atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			switch r.Header.Get("Authorization") {
			case "Bearer " + first, "Bearer " + replacement:
				if renamed.Load() {
					fmt.Fprint(w, `{"id":81,"login":"renamed"}`)
				} else {
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				}
			case "Bearer " + different:
				fmt.Fprint(w, `{"id":82,"login":"other"}`)
			default:
				w.WriteHeader(401)
			}
		case "/user/repos", "/users/renamed/repos":
			listReads.Add(1)
			fmt.Fprint(w, `[]`)
		case "/users/renamed":
			fmt.Fprint(w, `{"id":81,"login":"renamed"}`)
		default:
			t.Errorf("unexpected mock route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	factory := func(token string) *githubClient { copy := *client; copy.token = token; return &copy }
	s.clientFactory = factory
	if view, err := s.SaveSettings(SettingsInput{Username: "example", Token: first}); err != nil || view.AccountLogin != "example" || !view.TokenValid {
		t.Fatalf("initial binding failed: %v", err)
	}
	oldSlot := s.state.CredentialSelection
	oldJSON := workspaceBytes(t, s.path)
	for _, tc := range []struct {
		name, username, token string
		keychain, disk        bool
		expected              error
	}{
		{name: "other token", username: "example", token: different, expected: errGitHubIdentityMismatch},
		{name: "changed username with old token", username: "other", expected: errGitHubLoginMismatch},
		{name: "keychain failure", username: "example", token: replacement, keychain: true, expected: errWriteCredentialSlot},
		{name: "disk failure", username: "example", token: replacement, disk: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failSlot = tc.keychain
			if tc.disk {
				s.store.saveOps.rename = func(string, string) error { return errors.New("synthetic rename failure") }
			}
			defer func() { failSlot = false; s.store.saveOps.rename = nil }()
			if _, err := s.SaveSettings(SettingsInput{Username: tc.username, Token: tc.token}); err == nil || tc.expected != nil && !errors.Is(err, tc.expected) {
				t.Fatalf("wrong settings result: %v", err)
			}
			if !bytes.Equal(oldJSON, workspaceBytes(t, s.path)) || s.state.CredentialSelection != oldSlot || s.token.Token != first || len(values) != 1 || values[oldSlot] != first || listReads.Load() != 0 {
				t.Fatal("failed settings change altered the previous credential, disk, or remote scope")
			}
		})
	}
	renamed.Store(true)
	if view, err := s.SaveSettings(SettingsInput{Username: "example", Token: replacement}); err != nil || view.AccountLogin != "renamed" || view.Username != "renamed" {
		t.Fatalf("same-ID rename and token replacement failed: %v", err)
	}
	newSlot := s.state.CredentialSelection
	if newSlot == oldSlot || len(values) != 1 || values[newSlot] != replacement {
		t.Fatal("new slot was not committed while retiring the previous slot")
	}
	if err := s.closeWorkspace(); err != nil {
		t.Fatal(err)
	}
	reopened := &Service{tokenDeps: deps, clientFactory: factory}
	if err := reopened.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.closeWorkspace() })
	if report, err := reopened.SyncNow(t.Context()); err != nil || report.Run.Coverage != syncComplete || reopened.state.AccountID != 81 || !reopened.token.verified {
		t.Fatalf("restart lost identity or credential: %+v, %v", report.Run, err)
	}
	data, err := encodeWorkspaceExport(reopened.state, time.Now())
	if err != nil || strings.Contains(string(data), newSlot) || strings.Contains(string(data), replacement) {
		t.Fatalf("export exposed local credential selection: %v", err)
	}
	portable, err := decodeWorkspaceExport(data)
	if err != nil || portable.AccountID != 81 || portable.CredentialSelection != "" {
		t.Fatalf("export did not preserve only portable account identity: %v", err)
	}
	if _, err := reopened.SaveSettings(SettingsInput{Username: "renamed", ClearToken: true}); err != nil || reopened.state.CredentialSelection != disconnectedCredential || len(values) != 0 {
		t.Fatalf("disconnect did not commit and retire selected credentials: %v", err)
	}
	if _, err := reopened.SyncNow(t.Context()); err != nil || reopened.token.Token != "" || listReads.Load() != 2 {
		t.Fatalf("disconnect did not remain public-only for the bound account: %v", err)
	}
}

func TestAF3ConsistentLegacyNeedsExplicitConfirmation(t *testing.T) {
	dir := t.TempDir()
	fixture := &appState{Version: dataVersion, User: UserProfile{Login: "example"}, Settings: Settings{Username: "example"},
		Projects: []*Project{{ID: 24, Name: "held", FullName: "example/held", Stage: StageBuilding, Notes: "preserved"}}}
	if err := saveState(filepath.Join(dir, "vibedeck.json"), fixture); err != nil {
		t.Fatal(err)
	}
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/example" {
			t.Errorf("unexpected mock route %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `{"id":81,"login":"example"}`)
	})
	s.clientFactory = func(string) *githubClient { return client }
	if _, err := s.SyncNow(t.Context()); !errors.Is(err, errLegacyIdentityConfirm) || s.state.AccountID != 0 {
		t.Fatalf("legacy data implicitly bound: %v", err)
	}
	view, err := s.SaveSettings(SettingsInput{Username: "example", ConfirmLegacyOwner: true})
	if err != nil || view.AccountState != "bound" || s.state.AccountID != 81 || s.state.Projects[0].Notes != "preserved" {
		t.Fatalf("explicit confirmation failed or altered legacy data: %v", err)
	}
}

func TestAF3SameLoginWithDifferentRepoOwnerIsRejected(t *testing.T) {
	s := testSyncService(t)
	var details atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			fmt.Fprint(w, `[{"id":24,"name":"held","full_name":"example/held","owner":{"id":82}}]`)
		default:
			details.Add(1)
			w.WriteHeader(404)
		}
	})
	if _, err := s.runSync(t.Context(), client, "example", true, false); !errors.Is(err, errGitHubIdentityMismatch) || details.Load() != 0 || len(s.state.Projects) != 0 {
		t.Fatalf("account proof did not protect the repository list: %v", err)
	}
}
