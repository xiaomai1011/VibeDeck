package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const af3FakeSlot = "slot-0123456789abcdef0123456789abcdef"

func TestAF3CredentialSelectionSyntax(t *testing.T) {
	for _, selection := range []string{"", disconnectedCredential, externalCredential, af3FakeSlot} {
		if !validCredentialSelection(selection) {
			t.Errorf("valid selection rejected: %q", selection)
		}
	}
	for _, selection := range []string{
		tokenSecretKey, "DISCONNECTED", " external", "slot-", af3FakeSlot + "0", af3FakeSlot[0:36],
		strings.ToUpper(af3FakeSlot), "slot-" + strings.Repeat("A", 32), "slot-" + strings.Repeat("0", 31) + "g",
	} {
		if validCredentialSelection(selection) {
			t.Errorf("invalid selection accepted: %q", selection)
		}
	}
}

func TestAF3CredentialSelectedProviderPriority(t *testing.T) {
	const (
		legacy = "synthetic-legacy"
		env    = "synthetic-dedicated"
		cli    = "synthetic-cli"
	)
	tests := []struct {
		name                    string
		selection               string
		dedicated               string
		allowExternal, allowCLI bool
		wantToken, wantSource   string
		wantCalls               []string
	}{
		{
			name: "default uses legacy first", dedicated: env, allowExternal: true, allowCLI: true,
			wantToken: legacy, wantSource: tokenSourceKeychain, wantCalls: []string{"legacy"},
		},
		{
			name: "external uses dedicated without generic consent", selection: externalCredential, dedicated: env,
			wantToken: env, wantSource: tokenSourceDedicatedEnv, wantCalls: []string{tokenSourceDedicatedEnv},
		},
		{
			name: "external respects the CLI gate", selection: externalCredential, allowExternal: true,
			wantSource: tokenSourceNone, wantCalls: []string{tokenSourceDedicatedEnv, tokenSourceGitHubEnv, tokenSourceGHEnv},
		},
		{
			name: "external may use CLI with consent", selection: externalCredential, allowExternal: true, allowCLI: true,
			wantToken: cli, wantSource: tokenSourceCLI, wantCalls: []string{tokenSourceDedicatedEnv, tokenSourceGitHubEnv, tokenSourceGHEnv, "cli"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			s := &Service{tokenDeps: &tokenPolicyDeps{
				LoadKeychain: func() ([]byte, error) {
					calls = append(calls, "legacy")
					return []byte(legacy), nil
				},
				LoadSlot: func(string) ([]byte, error) {
					t.Fatal("default and external selections cannot load a slot")
					return nil, nil
				},
				ReadEnv: func(key string) string {
					calls = append(calls, key)
					if key == tokenSourceDedicatedEnv {
						return tc.dedicated
					}
					return ""
				},
				ReadCLI: func(context.Context) string { calls = append(calls, "cli"); return cli },
			}}
			got := s.resolveSelectedToken(context.Background(), tc.selection, tc.allowExternal, tc.allowCLI)
			if got.Token != tc.wantToken || got.Source != tc.wantSource {
				t.Errorf("unexpected provider result: %v", got)
			}
			if !slices.Equal(calls, tc.wantCalls) {
				t.Errorf("provider calls = %v; want %v", calls, tc.wantCalls)
			}
		})
	}
}

func TestAF3CredentialSelectionDoesNotFallback(t *testing.T) {
	const synthetic = "synthetic-selected-secret"
	deps := tokenPolicyDeps{
		LoadKeychain: func() ([]byte, error) { t.Fatal("unexpected legacy read"); return nil, nil },
		ReadEnv:      func(string) string { t.Fatal("unexpected environment read"); return "" },
		EnvPresent:   func(string) bool { t.Fatal("unexpected environment probe"); return false },
		CLIAvailable: func() bool { t.Fatal("unexpected CLI probe"); return false },
		ReadCLI:      func(context.Context) string { t.Fatal("unexpected CLI read"); return "" },
	}
	s := &Service{tokenDeps: &deps}
	ctx := context.Background()
	var loadCalls []string
	var loadSecret string
	var loadErr error
	deps.LoadSlot = func(key string) ([]byte, error) {
		loadCalls = append(loadCalls, key)
		return []byte(loadSecret), loadErr
	}
	for _, selection := range []string{disconnectedCredential, tokenSecretKey} {
		got := s.resolveSelectedToken(ctx, selection, true, true)
		if got.Token != "" || got.Source != tokenSourceNone || got.ConsentSource != "" {
			t.Errorf("selection %q should be public-only: %v", selection, got)
		}
	}
	if len(loadCalls) != 0 {
		t.Fatal("public access must skip the slot lookup")
	}
	loadSecret = " " + synthetic + "\n"
	got := s.resolveSelectedToken(ctx, af3FakeSlot, true, true)
	if got.Token != synthetic || got.Source != tokenSourceKeychain || got.External || got.Warning != "" {
		t.Errorf("unexpected selected slot result: %v", got)
	}
	if strings.Contains(fmt.Sprintf("%+v", got), synthetic) {
		t.Error("selected credential leaked through formatting")
	}
	loadErr = errors.New(synthetic + " " + af3FakeSlot)
	got = s.resolveSelectedToken(ctx, af3FakeSlot, true, true)
	if got.Token != "" || got.Source != tokenSourceKeychain || got.ConsentSource != "" || got.Warning == "" ||
		strings.Contains(got.Warning, synthetic) || strings.Contains(got.Warning, af3FakeSlot) {
		t.Error("slot error must yield only a safe warning")
	}
	loadErr, loadSecret = nil, " \n"
	got = s.resolveSelectedToken(ctx, af3FakeSlot, true, true)
	if got.Token != "" || got.Source != tokenSourceKeychain || got.Warning == "" {
		t.Errorf("blank selected slot must fail closed: %v", got)
	}
	if !slices.Equal(loadCalls, []string{af3FakeSlot, af3FakeSlot, af3FakeSlot}) {
		t.Errorf("slot loads must address the selected slot exactly: %v", loadCalls)
	}
	deps.LoadSlot = nil
	if got := s.resolveSelectedToken(ctx, af3FakeSlot, true, true); got.Token != "" || got.Warning == "" {
		t.Errorf("unavailable fake loader must fail closed: %v", got)
	}
}

func TestAF3CredentialStageAndDrop(t *testing.T) {
	const (
		legacy = "synthetic-legacy"
		staged = "synthetic-staged"
	)
	values := map[string]string{tokenSecretKey: legacy, af3FakeSlot: "synthetic-existing-slot"}
	var saves, drops []string
	var saveFails, dropFails bool
	deps := tokenPolicyDeps{
		LoadKeychain: func() ([]byte, error) { t.Fatal("unexpected legacy read"); return nil, nil },
		LoadSlot:     func(string) ([]byte, error) { t.Fatal("staging/deleting must skip credential reads"); return nil, nil },
		SaveSlot: func(key string, secret []byte) error {
			saves = append(saves, key)
			values[key] = string(secret)
			if saveFails {
				return errors.New("partial write " + key + " " + string(secret))
			}
			return nil
		},
		DeleteSlot: func(key string) error {
			drops = append(drops, key)
			if dropFails {
				return errors.New("delete failed " + key + " " + values[key])
			}
			delete(values, key)
			return nil
		},
	}
	s := &Service{tokenDeps: &deps}
	first, err := s.stageCredential(staged)
	if err != nil || !isCredentialSlot(first) || values[first] != staged {
		t.Fatal("staging must write to a generated slot")
	}
	second, err := s.stageCredential(staged)
	if err != nil || !isCredentialSlot(second) || second == first || values[second] != staged {
		t.Fatal("staging again must allocate a fresh slot")
	}
	if err := s.dropStagedCredential(first); err != nil || values[first] != "" || values[second] != staged {
		t.Fatal("deleting the first slot must preserve the second")
	}
	for _, selection := range []string{"", tokenSecretKey, disconnectedCredential, externalCredential, "slot-invalid"} {
		if err := s.dropStagedCredential(selection); err != errDeleteCredentialSlot {
			t.Errorf("drop should reject non-slot selection %q", selection)
		}
	}
	if !slices.Equal(drops, []string{first}) {
		t.Errorf("only the valid slot may be deleted: %v", drops)
	}
	if values[tokenSecretKey] != legacy || values[af3FakeSlot] != "synthetic-existing-slot" {
		t.Fatal("staging and deleting must preserve existing credentials")
	}

	saveFails = true
	if key, err := s.stageCredential(staged); key != "" || err != errWriteCredentialSlot {
		t.Fatal("a backend save failure must return a generic error and no selection")
	}
	if len(saves) != 3 || len(drops) != 2 || saves[2] != drops[1] || !isCredentialSlot(saves[2]) {
		t.Fatal("a backend save failure must attempt cleanup of the exact staged slot")
	}
	if _, exists := values[saves[2]]; exists {
		t.Error("cleanup did not remove the partially written credential")
	}
	dropFails = true
	if err := s.dropStagedCredential(second); err != errDeleteCredentialSlot || values[second] != staged {
		t.Error("a backend delete failure must return a generic error")
	}
	deps.SaveSlot, deps.DeleteSlot = nil, nil
	if key, err := s.stageCredential(staged); key != "" || err != errWriteCredentialSlot {
		t.Error("an unavailable fake saver must fail closed")
	}
	if err := s.dropStagedCredential(second); err != errDeleteCredentialSlot {
		t.Error("an unavailable fake deleter must fail closed")
	}
}
