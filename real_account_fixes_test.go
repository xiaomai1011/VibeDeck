package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSaveSettingsResolvesGHCLITokenImmediatelyAndConfirmsLegacyOwner(t *testing.T) {
	t.Run("opt-in immediately resolves gh CLI token", func(t *testing.T) {
		const cliToken = "gho_synthetic_cli_1234"
		var cliCalls atomic.Int32
		s := testSyncService(t)
		s.tokenDeps = &tokenPolicyDeps{
			CLIAvailable: func() bool { return true },
			ReadCLI: func(ctx context.Context) string {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("expected bounded deadline for gh CLI lookup")
				}
				cliCalls.Add(1)
				return cliToken
			},
		}
		// Refresh initial anonymous token state without CLI.
		s.token = s.resolveSelectedToken(context.Background(), s.state.CredentialSelection, false, false)
		before := s.settingsViewLocked()
		if before.TokenSource != "未配置" || before.TokenConsentSource != "GitHub CLI" || cliCalls.Load() != 0 {
			t.Fatalf("unexpected initial settings view: %+v calls=%d", before, cliCalls.Load())
		}

		allow := true
		view, err := s.SaveSettings(SettingsInput{
			Username:           "example",
			IncludeForks:       true,
			AllowExternalToken: &allow,
		})
		if err != nil {
			t.Fatalf("SaveSettings failed: %v", err)
		}
		if cliCalls.Load() != 1 {
			t.Fatalf("ReadCLI calls = %d, want 1", cliCalls.Load())
		}
		if view.TokenSource != "GitHub CLI" || view.TokenHint != maskToken(cliToken) || !view.TokenExternal || view.TokenSaved || !view.AllowExternalToken {
			t.Fatalf("unexpected settings view after opt-in: %+v", view)
		}
		if s.token.Token != cliToken || s.token.Source != tokenSourceCLI {
			t.Fatalf("in-memory token not updated: %v", s.token)
		}
	})

	t.Run("opt-in with ConfirmLegacyOwner uses freshly resolved gh CLI token", func(t *testing.T) {
		const cliToken = "gho_synthetic_cli_5678"
		dir := t.TempDir()
		fixture := &appState{
			Version:  dataVersion,
			User:     UserProfile{Login: "alice"},
			Settings: Settings{Username: "alice"},
			Projects: []*Project{{ID: 24, Name: "app", FullName: "alice/app", Stage: StageBuilding, Notes: "keep"}},
		}
		if err := saveState(filepath.Join(dir, "vibedeck.json"), fixture); err != nil {
			t.Fatal(err)
		}
		var sawAuthUser atomic.Bool
		client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/user":
				if r.Header.Get("Authorization") != "Bearer "+cliToken {
					t.Errorf("expected Bearer gh CLI token, got %q", r.Header.Get("Authorization"))
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				sawAuthUser.Store(true)
				w.Header().Set("X-OAuth-Scopes", "repo")
				fmt.Fprint(w, `{"id":81,"login":"alice","name":"Alice"}`)
			default:
				t.Errorf("unexpected anonymous or extra request: %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		s := &Service{
			tokenDeps: &tokenPolicyDeps{
				CLIAvailable: func() bool { return true },
				ReadCLI:      func(context.Context) string { return cliToken },
			},
			clientFactory: func(token string) *githubClient {
				copy := *client
				copy.token = token
				return &copy
			},
		}
		if err := s.openWorkspaceLocked(dir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.closeWorkspace() })

		allow := true
		view, err := s.SaveSettings(SettingsInput{
			Username:           "alice",
			AllowExternalToken: &allow,
			ConfirmLegacyOwner: true,
		})
		if err != nil {
			t.Fatalf("SaveSettings failed: %v", err)
		}
		if !sawAuthUser.Load() {
			t.Fatal("identify did not authenticate with the freshly resolved gh CLI token")
		}
		if view.AccountState != "bound" || view.TokenSource != "GitHub CLI" || view.TokenHint != maskToken(cliToken) || !view.TokenValid {
			t.Fatalf("unexpected bound settings view: %+v", view)
		}
		if s.state.AccountID != 81 || s.state.Projects[0].Notes != "keep" {
			t.Fatalf("unexpected bound state: accountID=%d", s.state.AccountID)
		}
	})

	t.Run("already opted-in without cached token resolves gh CLI on save", func(t *testing.T) {
		const cliToken = "gho_synthetic_cli_9999"
		s := testSyncService(t)
		s.state.Settings.AllowExternalToken = true
		s.token = tokenInfo{tokenPolicyResult: tokenPolicyResult{Source: tokenSourceNone}}
		s.tokenDeps = &tokenPolicyDeps{
			CLIAvailable: func() bool { return true },
			ReadCLI:      func(context.Context) string { return cliToken },
		}

		view, err := s.SaveSettings(SettingsInput{Username: "example", IncludeForks: false})
		if err != nil {
			t.Fatalf("SaveSettings failed: %v", err)
		}
		if view.TokenSource != "GitHub CLI" || view.TokenHint != maskToken(cliToken) {
			t.Fatalf("expected immediate gh CLI resolution, got %+v", view)
		}
	})

	t.Run("consent false never invokes gh CLI", func(t *testing.T) {
		s := testSyncService(t)
		s.tokenDeps = &tokenPolicyDeps{
			CLIAvailable: func() bool { return true },
			ReadCLI: func(context.Context) string {
				t.Fatal("ReadCLI must not be invoked when AllowExternalToken is false")
				return ""
			},
		}
		deny := false
		view, err := s.SaveSettings(SettingsInput{Username: "example", AllowExternalToken: &deny})
		if err != nil {
			t.Fatalf("SaveSettings failed: %v", err)
		}
		if view.TokenSource != "未配置" || view.TokenHint != "" {
			t.Fatalf("unexpected token state: %+v", view)
		}
	})
}

func TestConnectionWithOptionsEvaluatesUnsavedFormWithoutMutatingState(t *testing.T) {
	const cliToken = "gho_synthetic_test_4321"
	const dedicatedToken = "github_pat_dedicated_env_only"
	dir := t.TempDir()
	fixture := &appState{
		Version:             dataVersion,
		User:                UserProfile{Login: "alice"},
		Settings:            Settings{Username: "alice", AllowExternalToken: false},
		CredentialSelection: disconnectedCredential,
		Projects:            []*Project{{ID: 24, Name: "app", FullName: "alice/app", Stage: StageBuilding}},
	}
	if err := saveState(filepath.Join(dir, "vibedeck.json"), fixture); err != nil {
		t.Fatal(err)
	}
	var authCalls, anonCalls atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			authHeader := r.Header.Get("Authorization")
			if authHeader != "Bearer "+cliToken && authHeader != "Bearer "+dedicatedToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			authCalls.Add(1)
			w.Header().Set("X-OAuth-Scopes", "repo")
			fmt.Fprint(w, `{"id":81,"login":"alice","name":"Alice","public_repos":3,"total_private_repos":null}`)
		case "/user/repos":
			fmt.Fprint(w, `[{"id":101,"private":true}]`)
		case "/users/alice":
			anonCalls.Add(1)
			fmt.Fprint(w, `{"id":81,"login":"alice","public_repos":3}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s := &Service{
		tokenDeps: &tokenPolicyDeps{
			CLIAvailable: func() bool { return true },
			ReadCLI:      func(context.Context) string { return cliToken },
		},
		clientFactory: func(token string) *githubClient {
			copy := *client
			copy.token = token
			return &copy
		},
	}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })

	beforeBytes, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}

	// Default TestConnection (without options) stays anonymous and hits legacy confirmation error.
	plain := s.TestConnection("alice", "")
	if plain.HasToken || plain.Login != "" || plain.Message != errLegacyIdentityConfirm.Error() || anonCalls.Load() != 1 || authCalls.Load() != 0 {
		t.Fatalf("unexpected default TestConnection result: %+v", plain)
	}

	// Unsaved options (AllowExternalToken=true + ConfirmLegacyOwner=true) succeed using gh CLI without mutating workspace or s.token.
	allow := true
	info := s.TestConnectionWithOptions("alice", "", TestConnectionOptions{
		AllowExternalToken: &allow,
		ConfirmLegacyOwner: true,
	})
	if info.Message != "连接成功" || info.Login != "alice" || !info.HasToken || !info.TokenValid || info.TokenSource != "GitHub CLI" || !info.TokenExternal {
		t.Fatalf("unexpected TestConnectionWithOptions result: %+v", info)
	}
	if info.PrivateRepos != 1 || !info.PrivateReposKnown || !info.HasPrivateAccess {
		t.Fatalf("unexpected private repo info: %+v", info)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("auth calls = %d, want 1", authCalls.Load())
	}

	afterBytes, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("TestConnectionWithOptions modified vibedeck.json on disk")
	}
	if s.state.AccountID != 0 || s.state.Settings.AllowExternalToken || s.state.CredentialSelection != disconnectedCredential || s.token.Token != "" || s.token.Source != tokenSourceNone {
		t.Fatalf("TestConnectionWithOptions mutated in-memory state or token: accountID=%d allow=%t sel=%q token=%v",
			s.state.AccountID, s.state.Settings.AllowExternalToken, s.state.CredentialSelection, s.token)
	}

	// ConfirmLegacyOwner on a legacy workspace whose saved AllowExternalToken is already true
	// must NOT mutate s.token or bump cacheGeneration (ETag cache stays intact).
	s.state.AccountID = 0
	s.state.Settings.AllowExternalToken = true
	s.state.CredentialSelection = externalCredential
	s.token = tokenInfo{}
	genBefore := s.cacheGeneration
	legacyCheck := s.TestConnectionWithOptions("alice", "", TestConnectionOptions{ConfirmLegacyOwner: true})
	if legacyCheck.Message != "连接成功" || !legacyCheck.HasToken || legacyCheck.TokenSource != "GitHub CLI" {
		t.Fatalf("expected legacy ConfirmLegacyOwner check to succeed via gh CLI, got %+v", legacyCheck)
	}
	if s.token.Token != "" || s.cacheGeneration != genBefore {
		t.Fatalf("unsaved ConfirmLegacyOwner mutated s.token or cacheGeneration: token=%v gen=%d->%d", s.token, genBefore, s.cacheGeneration)
	}

	// Unchecking AllowExternalToken in form while persisted setting is true tests anonymously without wiping s.token.
	s.state.AccountID = 81
	s.state.Settings.AllowExternalToken = true
	s.state.CredentialSelection = externalCredential
	s.token = tokenInfo{tokenPolicyResult: makeTokenPolicyResult(cliToken, tokenSourceCLI), verified: true}
	deny := false
	uncheck := s.TestConnectionWithOptions("alice", "", TestConnectionOptions{AllowExternalToken: &deny})
	if uncheck.Message != "连接成功" || uncheck.HasToken || uncheck.Login != "alice" {
		t.Fatalf("expected anonymous check when AllowExternalToken=false override passed, got %+v", uncheck)
	}
	if s.token.Token != cliToken || !s.state.Settings.AllowExternalToken || s.state.CredentialSelection != externalCredential {
		t.Fatal("unsaved AllowExternalToken=false override mutated saved token or settings")
	}

	// Dedicated VIBEDECK_GITHUB_TOKEN remains active when AllowExternalToken=false override is passed (matching SaveSettings).
	s.tokenDeps.ReadEnv = func(key string) string {
		if key == tokenSourceDedicatedEnv {
			return dedicatedToken
		}
		return ""
	}
	dedicatedCheck := s.TestConnectionWithOptions("alice", "", TestConnectionOptions{AllowExternalToken: &deny})
	if dedicatedCheck.Message != "连接成功" || !dedicatedCheck.HasToken || dedicatedCheck.TokenSource != "VIBEDECK_GITHUB_TOKEN" {
		t.Fatalf("expected dedicated VIBEDECK_GITHUB_TOKEN to stay active with AllowExternalToken=false, got %+v", dedicatedCheck)
	}
	s.tokenDeps.ReadEnv = nil

	// ConfirmLegacyOwner on a bound/non-confirmable workspace rejects immediately without HTTP.
	callsBefore := authCalls.Load() + anonCalls.Load()
	rejected := s.TestConnectionWithOptions("alice", "", TestConnectionOptions{ConfirmLegacyOwner: true})
	if rejected.Message != errLegacyIdentityUnknown.Error() || authCalls.Load()+anonCalls.Load() != callsBefore {
		t.Fatalf("expected errLegacyIdentityUnknown without network call, got %+v", rejected)
	}
}

func TestConnectionPrivateRepoCountFallbackAndScope(t *testing.T) {
	const tok = "gho_synthetic_private_probe"

	cases := []struct {
		name              string
		userJSON          string
		oauthScopes       string
		reposStatus       int
		reposBody         string
		reposLink         string
		wantProbeCalled   bool
		wantPrivateRepos  int
		wantPrivateKnown  bool
		wantPrivateAccess bool
	}{
		{
			name:              "null total_private_repos falls back to /user/repos exact count",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":null}`,
			oauthScopes:       "repo",
			reposStatus:       http.StatusOK,
			reposBody:         `[{"id":1,"private":true},{"id":2,"private":true},{"id":3,"private":false}]`,
			wantProbeCalled:   true,
			wantPrivateRepos:  2,
			wantPrivateKnown:  true,
			wantPrivateAccess: true,
		},
		{
			name:              "null total_private_repos with paginated /user/repos sets known=false hasAccess=true",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":null}`,
			oauthScopes:       "repo",
			reposStatus:       http.StatusOK,
			reposBody:         `[{"id":1,"private":true}]`,
			reposLink:         `<https://api.github.com/user/repos?visibility=private&affiliation=owner&per_page=100&page=2>; rel="next"`,
			wantProbeCalled:   true,
			wantPrivateRepos:  1,
			wantPrivateKnown:  false,
			wantPrivateAccess: true,
		},
		{
			name:              "probe 404 is non-fatal and repo scope still marks hasPrivateAccess",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":null}`,
			oauthScopes:       "gist, repo, read:org",
			reposStatus:       http.StatusNotFound,
			reposBody:         `{"message":"Not Found"}`,
			wantProbeCalled:   true,
			wantPrivateRepos:  0,
			wantPrivateKnown:  false,
			wantPrivateAccess: true,
		},
		{
			name:              "probe 404 without repo scope stays unknown and false",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":null}`,
			oauthScopes:       "public_repo",
			reposStatus:       http.StatusNotFound,
			reposBody:         `{"message":"Not Found"}`,
			wantProbeCalled:   true,
			wantPrivateRepos:  0,
			wantPrivateKnown:  false,
			wantPrivateAccess: false,
		},
		{
			name:              "populated total_private_repos skips probe",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":4}`,
			oauthScopes:       "repo, read:user",
			wantProbeCalled:   false,
			wantPrivateRepos:  4,
			wantPrivateKnown:  true,
			wantPrivateAccess: true,
		},
		{
			name:              "populated owned_private_repos skips probe when total_private_repos is null",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":null,"owned_private_repos":3}`,
			oauthScopes:       "repo",
			wantProbeCalled:   false,
			wantPrivateRepos:  3,
			wantPrivateKnown:  true,
			wantPrivateAccess: true,
		},
		{
			name:              "explicit zero total_private_repos skips probe and marks known",
			userJSON:          `{"id":81,"login":"example","public_repos":5,"total_private_repos":0}`,
			oauthScopes:       "repo, read:user",
			wantProbeCalled:   false,
			wantPrivateRepos:  0,
			wantPrivateKnown:  true,
			wantPrivateAccess: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var probeCalled atomic.Bool
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/user":
					if tc.oauthScopes != "" {
						w.Header().Set("X-OAuth-Scopes", tc.oauthScopes)
					}
					fmt.Fprint(w, tc.userJSON)
				case "/user/repos":
					probeCalled.Store(true)
					q := r.URL.Query()
					if q.Get("visibility") != "private" || q.Get("affiliation") != "owner" || q.Get("per_page") != "100" {
						t.Errorf("unexpected private probe query: %s", r.URL.RawQuery)
					}
					if tc.reposLink != "" {
						w.Header().Set("Link", tc.reposLink)
					}
					if tc.reposStatus != 0 && tc.reposStatus != http.StatusOK {
						w.WriteHeader(tc.reposStatus)
					}
					fmt.Fprint(w, tc.reposBody)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			s := testSyncService(t)
			s.clientFactory = func(token string) *githubClient {
				copy := *client
				copy.token = token
				return &copy
			}
			info := s.TestConnection("example", tok)
			if info.Message != "连接成功" || info.Login != "example" || !info.TokenValid {
				t.Fatalf("TestConnection failed: %+v", info)
			}
			if probeCalled.Load() != tc.wantProbeCalled {
				t.Errorf("probeCalled = %t, want %t", probeCalled.Load(), tc.wantProbeCalled)
			}
			if info.PrivateRepos != tc.wantPrivateRepos || info.PrivateReposKnown != tc.wantPrivateKnown || info.HasPrivateAccess != tc.wantPrivateAccess {
				t.Errorf("got private=(%d, known=%t, access=%t), want (%d, known=%t, access=%t)",
					info.PrivateRepos, info.PrivateReposKnown, info.HasPrivateAccess,
					tc.wantPrivateRepos, tc.wantPrivateKnown, tc.wantPrivateAccess)
			}
		})
	}
}

func TestReadmeLinkedBadgeAttribute(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "[![License](https://img.shields.io/badge/l-MIT-blue)](LICENSE)\n\n" +
			"![Windows](docs/win.png)\n\n" +
			"[Documentation](docs/guide.md)\n\n" +
			"[Read ![Icon](docs/icon.png) guide](docs/mixed.md)\n\n" +
			"[**![CI](https://img.shields.io/badge/ci-ok-green)**](https://example.test/ci)\n\n" +
			"[![Bad](https://img.shields.io/badge/x-y-red)](javascript:alert(1))\n",
	}
	got, notice := renderReadmePreview(p)
	if notice != "" {
		t.Fatalf("unexpected notice: %q", notice)
	}
	for _, want := range []string{
		`<a href="https://github.com/example/demo/blob/main/LICENSE" data-readme-badge="1" target="_blank" rel="noreferrer noopener">[License]</a>`,
		`<a href="https://raw.githubusercontent.com/example/demo/main/docs/win.png" data-readme-image="1" target="_blank" rel="noreferrer noopener">[Windows]</a>`,
		`<a href="https://github.com/example/demo/blob/main/docs/guide.md" target="_blank" rel="noreferrer noopener">Documentation</a>`,
		`<a href="https://github.com/example/demo/blob/main/docs/mixed.md" target="_blank" rel="noreferrer noopener">Read [Icon] guide</a>`,
		`<a href="https://example.test/ci" data-readme-badge="1" target="_blank" rel="noreferrer noopener"><strong>[CI]</strong></a>`,
		`<a>[Bad]</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing expected HTML %q in:\n%s", want, got)
		}
	}

	// Sanitizer must never accept spoofed data-readme-badge on raw HTML without an <img>.
	spoofed, notice := sanitizeReadmePreview(strings.NewReader(`<a href="https://example.test/guide" data-readme-badge="1">Guide</a>`), p, maxReadmeHTMLBytes)
	if notice != "" || strings.Contains(spoofed, `data-readme-badge`) {
		t.Fatalf("spoofed data-readme-badge survived sanitization: %q notice=%q", spoofed, notice)
	}
}

func TestReadmeVariationSelectorAnchorPreserved(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "[免责声明](#%EF%B8%8F-免责声明请先读这一段)\n\n" +
			"## ⚠️ 免责声明（请先读这一段）\n",
	}
	got, notice := renderReadmePreview(p)
	if notice != "" {
		t.Fatalf("unexpected notice: %q", notice)
	}
	for _, want := range []string{
		`<a href="#-免责声明请先读这一段">免责声明</a>`,
		`<h2 id="-免责声明请先读这一段">`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing expected HTML %q in:\n%s", want, got)
		}
	}
}
