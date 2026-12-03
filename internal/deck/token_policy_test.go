package deck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResolveTokenPolicy(t *testing.T) {
	const (
		saved     = "ghp_synthetic_saved"
		dedicated = "github_pat_synthetic_dedicated"
		githubEnv = "github_pat_synthetic_github_env"
		ghEnv     = "github_pat_synthetic_gh_env"
		cli       = "gho_synthetic_cli"
		load      = "load keychain"
		cliCheck  = "check gh executable"
		cliRead   = "read gh credential"
	)
	allEnv := map[string]string{
		"VIBEDECK_GITHUB_TOKEN": " " + dedicated + "\n",
		"GITHUB_TOKEN":          githubEnv,
		"GH_TOKEN":              ghEnv,
	}
	genericEnv := map[string]string{"GITHUB_TOKEN": githubEnv, "GH_TOKEN": ghEnv}
	tests := []struct {
		name         string
		saved        string
		keychainErr  error
		env          map[string]string
		cliAvailable bool
		cliToken     string
		allow        bool
		wantToken    string
		wantSource   string
		wantExternal bool
		wantConsent  string
		wantWarning  bool
		wantCalls    []string
	}{
		{
			name: "keychain wins and no lower-priority providers are queried", saved: "\t" + saved + "\n", env: allEnv,
			cliAvailable: true, cliToken: cli, allow: true,
			wantToken: saved, wantSource: "keychain", wantWarning: true, wantCalls: []string{load},
		},
		{
			name: "dedicated env is explicit even without generic consent", saved: "\t\n", env: allEnv,
			cliAvailable: true, cliToken: cli,
			wantToken: dedicated, wantSource: "VIBEDECK_GITHUB_TOKEN", wantExternal: true,
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN"},
		},
		{
			name: "dedicated env outranks opted-in generic env", env: allEnv, allow: true,
			wantToken: dedicated, wantSource: "VIBEDECK_GITHUB_TOKEN", wantExternal: true,
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN"},
		},
		{
			name: "generic env presence does not read a secret or execute gh", env: genericEnv,
			cliAvailable: true, cliToken: cli,
			wantSource: "none", wantConsent: "GITHUB_TOKEN",
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "present GITHUB_TOKEN"},
		},
		{
			name: "GH_TOKEN presence is also detected without consent", env: map[string]string{"GH_TOKEN": ghEnv},
			wantSource: "none", wantConsent: "GH_TOKEN",
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "present GITHUB_TOKEN", "present GH_TOKEN"},
		},
		{
			name: "installed gh is only a consent hint", cliAvailable: true, cliToken: cli,
			wantSource: "none", wantConsent: "gh",
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "present GITHUB_TOKEN", "present GH_TOKEN", cliCheck},
		},
		{
			name: "missing sources preserve anonymous access", wantSource: "none",
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "present GITHUB_TOKEN", "present GH_TOKEN", cliCheck},
		},
		{
			name: "opt-in prefers GITHUB_TOKEN to GH_TOKEN and gh", env: genericEnv, allow: true, cliToken: cli,
			wantToken: githubEnv, wantSource: "GITHUB_TOKEN", wantExternal: true,
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "read GITHUB_TOKEN"},
		},
		{
			name: "opt-in falls back to GH_TOKEN when GITHUB_TOKEN is blank", allow: true, cliToken: cli,
			env:       map[string]string{"GITHUB_TOKEN": " \n", "GH_TOKEN": ghEnv},
			wantToken: ghEnv, wantSource: "GH_TOKEN", wantExternal: true,
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "read GITHUB_TOKEN", "read GH_TOKEN"},
		},
		{
			name: "opt-in falls back to gh without surfacing keychain errors", allow: true, cliToken: cli + "\r\n",
			saved: saved, keychainErr: errors.New("synthetic keychain failure"),
			wantToken: cli, wantSource: "gh", wantExternal: true, wantWarning: true,
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "read GITHUB_TOKEN", "read GH_TOKEN", cliRead},
		},
		{
			name: "opted-in gh failure preserves anonymous access", allow: true, wantSource: "none",
			wantCalls: []string{load, "read VIBEDECK_GITHUB_TOKEN", "read GITHUB_TOKEN", "read GH_TOKEN", cliRead},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			got := resolveTokenPolicy(context.Background(), tc.allow, tokenPolicyDeps{
				LoadKeychain: func() ([]byte, error) {
					calls = append(calls, load)
					return []byte(tc.saved), tc.keychainErr
				},
				ReadEnv: func(key string) string {
					calls = append(calls, "read "+key)
					return tc.env[key]
				},
				EnvPresent: func(key string) bool {
					calls = append(calls, "present "+key)
					_, present := tc.env[key]
					return present
				},
				CLIAvailable: func() bool {
					calls = append(calls, cliCheck)
					return tc.cliAvailable
				},
				ReadCLI: func(context.Context) string {
					calls = append(calls, cliRead)
					return tc.cliToken
				},
			})
			if !slices.Equal(calls, tc.wantCalls) {
				t.Errorf("provider calls = %v; want %v", calls, tc.wantCalls)
			}
			if got.Token != tc.wantToken || got.Source != tc.wantSource || got.External != tc.wantExternal ||
				got.ConsentSource != tc.wantConsent || (got.Warning != "") != tc.wantWarning {
				t.Errorf("unexpected result: %v (token matches expected: %t)", got, got.Token == tc.wantToken)
			}
		})
	}
}

func TestResolveTokenPolicyCLICancellation(t *testing.T) {
	t.Run("expired deadline skips CLI", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
		defer cancel()
		got := resolveTokenPolicy(ctx, true, tokenPolicyDeps{ReadCLI: func(context.Context) string {
			t.Fatal("CLI was called after deadline")
			return ""
		}})
		if got.Token != "" || got.Source != "none" {
			t.Errorf("expected anonymous access after timeout; got %v", got)
		}
	})
	t.Run("CLI receives context and a late token is ignored", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		called := false
		got := resolveTokenPolicy(ctx, true, tokenPolicyDeps{ReadCLI: func(cliCtx context.Context) string {
			called = true
			if cliCtx != ctx {
				t.Error("CLI did not receive the caller's context")
			}
			cancel()
			return "gho_synthetic_late_result"
		}})
		if !called || got.Token != "" || got.Source != "none" {
			t.Errorf("expected anonymous access after cancellation; called=%t, got %v", called, got)
		}
	})
}

func TestTokenPermissionWarning(t *testing.T) {
	tests := []struct {
		name   string
		token  string
		scopes string
		warn   bool
	}{
		{"classic PAT", "ghp_synthetic", "", true},
		{"OAuth", "gho_synthetic", "read:org", true},
		{"app user token", "ghu_synthetic", "", true},
		{"fine-grained unknown grants", "github_pat_synthetic", "", false},
		{"limited and unknown scopes", "opaque_synthetic", "read:user, read:org, example_unknown", false},
		{"wide repo scope", "opaque_synthetic", "read:user, repo", true},
		{"workflow scope", "opaque_synthetic", "workflow", true},
		{"delete_repo scope", "opaque_synthetic", "delete_repo", true},
		{"security scope", "opaque_synthetic", "security_events", true},
		{"admin scope", "opaque_synthetic", "read:org, admin:org", true},
		{"write scope", "opaque_synthetic", "write:packages", true},
		{"no credential", " \n", "repo", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tokenPermissionWarning(tc.token, tc.scopes)
			if (got != "") != tc.warn {
				t.Errorf("warning was present = %t; want %t", got != "", tc.warn)
			} else if tc.warn && !strings.Contains(got, "Metadata / Contents") {
				t.Errorf("warning lacks minimum-permission guidance")
			}
		})
	}
}

func TestTokenPolicyResultRedactsCredential(t *testing.T) {
	const secret = "ghp_synthetic_redaction_probe"
	r := resolveTokenPolicy(context.Background(), false, tokenPolicyDeps{
		LoadKeychain: func() ([]byte, error) { return []byte(secret), nil },
	})
	if r.Token != secret {
		t.Fatal("expected the selected credential to be available in memory")
	}
	blob, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(blob, &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["Token"]; exists || strings.Contains(string(blob), secret) || string(fields["Source"]) != `"keychain"` {
		t.Error("JSON must contain source metadata but no token")
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		if printed := fmt.Sprintf(verb, r); strings.Contains(printed, secret) || !strings.Contains(printed, "keychain") {
			t.Errorf("formatter %s must include source metadata but hide the credential", verb)
		}
	}
	if warning := tokenPermissionWarning(secret, "repo, "+secret); strings.Contains(warning, secret) {
		t.Error("permission warning echoed the raw header or credential")
	}
}
