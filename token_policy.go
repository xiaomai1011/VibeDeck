package main

import (
	"context"
	"fmt"
	"strings"
)

const (
	tokenSourceNone         = "none"
	tokenSourceKeychain     = "keychain"
	tokenSourceDedicatedEnv = "VIBEDECK_GITHUB_TOKEN"
	tokenSourceGitHubEnv    = "GITHUB_TOKEN"
	tokenSourceGHEnv        = "GH_TOKEN"
	tokenSourceCLI          = "gh"

	disconnectedCredential = "disconnected"
	externalCredential     = "external"
	credentialSlotPrefix   = "slot-"
	credentialSlotBytes    = 16
)

func validCredentialSelection(selection string) bool {
	switch selection {
	case "", disconnectedCredential, externalCredential:
		return true
	default:
		return isCredentialSlot(selection)
	}
}

func isCredentialSlot(selection string) bool {
	encoded, ok := strings.CutPrefix(selection, credentialSlotPrefix)
	if !ok || len(encoded) != 2*credentialSlotBytes {
		return false
	}
	for i := range len(encoded) {
		c := encoded[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// tokenPolicyDeps separates presence checks from credential reads. EnvPresent and
// CLIAvailable must only test presence, not retrieve credentials or run gh.
// ReadCLI must respect its context and bound the runtime of the subprocess.
type tokenPolicyDeps struct {
	LoadKeychain func() ([]byte, error)
	LoadSlot     func(key string) ([]byte, error)
	SaveSlot     func(key string, secret []byte) error
	DeleteSlot   func(key string) error
	ReadEnv      func(string) string
	EnvPresent   func(string) bool
	CLIAvailable func() bool
	ReadCLI      func(context.Context) string
}

// tokenPolicyResult carries the in-memory credential and safe display metadata.
// ConsentSource is only a candidate (for example, gh might not be signed in).
type tokenPolicyResult struct {
	Token         string `json:"-"`
	Source        string
	External      bool
	ConsentSource string
	Warning       string
}

// Format keeps the credential out of accidental fmt-based logs for any verb.
func (r tokenPolicyResult) Format(s fmt.State, _ rune) {
	fmt.Fprintf(s, "tokenPolicyResult{Source: %q, External: %t, ConsentSource: %q, Warning: %q}",
		r.Source, r.External, r.ConsentSource, r.Warning)
}

// resolveTokenPolicy selects a credential without reading generic credentials
// until the user opts in. A dedicated environment variable is explicit opt-in
// for that variable alone and never grants consent to other external providers.
func resolveTokenPolicy(ctx context.Context, allowExternal bool, deps tokenPolicyDeps) tokenPolicyResult {
	if deps.LoadKeychain != nil {
		if secret, err := deps.LoadKeychain(); err == nil {
			if token := strings.TrimSpace(string(secret)); token != "" {
				return makeTokenPolicyResult(token, tokenSourceKeychain)
			}
		}
	}
	if deps.ReadEnv != nil {
		if token := strings.TrimSpace(deps.ReadEnv(tokenSourceDedicatedEnv)); token != "" {
			return makeTokenPolicyResult(token, tokenSourceDedicatedEnv)
		}
	}

	result := tokenPolicyResult{Source: tokenSourceNone}
	genericSources := [...]string{tokenSourceGitHubEnv, tokenSourceGHEnv}
	if !allowExternal {
		for _, source := range genericSources {
			if deps.EnvPresent != nil && deps.EnvPresent(source) {
				result.ConsentSource = source
				return result
			}
		}
		if deps.CLIAvailable != nil && deps.CLIAvailable() {
			result.ConsentSource = tokenSourceCLI
		}
		return result
	}

	if deps.ReadEnv != nil {
		for _, source := range genericSources {
			if token := strings.TrimSpace(deps.ReadEnv(source)); token != "" {
				return makeTokenPolicyResult(token, source)
			}
		}
	}
	if deps.ReadCLI != nil && ctx.Err() == nil {
		if token := strings.TrimSpace(deps.ReadCLI(ctx)); token != "" && ctx.Err() == nil {
			return makeTokenPolicyResult(token, tokenSourceCLI)
		}
	}
	return result
}

func makeTokenPolicyResult(token, source string) tokenPolicyResult {
	return tokenPolicyResult{
		Token:    token,
		Source:   source,
		External: source != tokenSourceKeychain,
		Warning:  tokenPermissionWarning(token, ""),
	}
}

// tokenPermissionWarning only warns on recognizable broader access. An empty
// warning does not prove a token has minimum permissions. oauthScopes is the
// optional GitHub X-OAuth-Scopes response header; its contents aren't returned.
func tokenPermissionWarning(token, oauthScopes string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	for _, scope := range strings.Split(oauthScopes, ",") {
		if isWideTokenScope(strings.ToLower(strings.TrimSpace(scope))) {
			return "GitHub 报告此令牌具有较大权限，建议改用仅授予 Metadata / Contents 读取权限的细粒度令牌。"
		}
	}
	for _, prefix := range [...]string{"ghp_", "gho_", "ghu_"} {
		if strings.HasPrefix(token, prefix) {
			return "此类型的令牌可能具有较大权限，建议改用仅授予 Metadata / Contents 读取权限的细粒度令牌。"
		}
	}
	return ""
}

func isWideTokenScope(scope string) bool {
	switch scope {
	case "repo", "public_repo", "repo:status", "repo_deployment", "repo:invite", "delete_repo",
		"workflow", "security_events", "user", "gist", "notifications", "project", "codespace", "audit_log":
		return true
	}
	for _, prefix := range [...]string{"admin:", "write:", "delete:", "manage_runners:"} {
		if strings.HasPrefix(scope, prefix) {
			return true
		}
	}
	return false
}
