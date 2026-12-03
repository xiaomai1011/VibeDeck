package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

const tokenSecretKey = "github-token"

type tokenInfo struct {
	tokenPolicyResult
	invalid  bool
	verified bool
}

func nativeTokenDeps() tokenPolicyDeps {
	return tokenPolicyDeps{
		LoadKeychain: loadTokenSecret,
		LoadSlot:     loadTokenSlot,
		SaveSlot:     saveTokenSlot,
		DeleteSlot:   deleteTokenSlot,
		ReadEnv:      os.Getenv,
		EnvPresent:   func(key string) bool { _, ok := os.LookupEnv(key); return ok },
		CLIAvailable: platformGHCLIAvailable,
		ReadCLI:      platformReadGHCLIToken,
	}
}

func (s *Service) credentialDeps() tokenPolicyDeps {
	if s.tokenDeps != nil {
		return *s.tokenDeps
	}
	return nativeTokenDeps()
}

func (s *Service) resolveToken(ctx context.Context, allowExternal, allowCLI, includeKeychain bool) tokenInfo {
	if !allowExternalCredentials() || s.isolatedPreview {
		return tokenInfo{}
	}
	deps := s.credentialDeps()
	if !allowCLI {
		deps.ReadCLI = nil
	}
	if !includeKeychain {
		deps.LoadKeychain = nil
	}
	return tokenInfo{tokenPolicyResult: resolveTokenPolicy(ctx, allowExternal, deps)}
}

func (s *Service) resolveSelectedToken(ctx context.Context, selection string, allowExternal, allowCLI bool) tokenInfo {
	switch selection {
	case "", externalCredential:
		return s.resolveToken(ctx, allowExternal, allowCLI, selection == "")
	}
	if !isCredentialSlot(selection) {
		return tokenInfo{tokenPolicyResult: tokenPolicyResult{Source: tokenSourceNone}}
	}

	// A workspace that picked a slot must stay anonymous if it can't read it.
	// Another credential may belong to a different account.
	unavailable := tokenInfo{tokenPolicyResult: tokenPolicyResult{
		Source:  tokenSourceKeychain,
		Warning: "无法读取此工作区的系统凭据，请重新配置 Token。",
	}}
	if !allowExternalCredentials() || s.isolatedPreview {
		return unavailable
	}
	load := s.credentialDeps().LoadSlot
	if load == nil {
		return unavailable
	}
	secret, err := load(selection)
	if err != nil {
		return unavailable
	}
	token := strings.TrimSpace(string(secret))
	if token == "" {
		return unavailable
	}
	return tokenInfo{tokenPolicyResult: makeTokenPolicyResult(token, tokenSourceKeychain)}
}

var (
	errWriteCredentialSlot  = errors.New("无法写入系统凭据")
	errDeleteCredentialSlot = errors.New("无法删除系统凭据")
)

// stageCredential writes a fresh slot without touching the active credential.
func (s *Service) stageCredential(token string) (string, error) {
	if !allowExternalCredentials() || s.isolatedPreview || strings.TrimSpace(token) == "" {
		return "", errWriteCredentialSlot
	}
	deps := s.credentialDeps()
	if deps.SaveSlot == nil {
		return "", errWriteCredentialSlot
	}
	var entropy [credentialSlotBytes]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", errWriteCredentialSlot
	}
	selection := credentialSlotPrefix + hex.EncodeToString(entropy[:])
	if err := deps.SaveSlot(selection, []byte(token)); err != nil {
		// A backend can report failure after partially writing its value.
		if deps.DeleteSlot != nil {
			_ = deps.DeleteSlot(selection)
		}
		return "", errWriteCredentialSlot
	}
	return selection, nil
}

func (s *Service) dropStagedCredential(selection string) error {
	if !isCredentialSlot(selection) || !allowExternalCredentials() || s.isolatedPreview {
		return errDeleteCredentialSlot
	}
	if drop := s.credentialDeps().DeleteSlot; drop == nil || drop(selection) != nil {
		return errDeleteCredentialSlot
	}
	return nil
}

// gh may access a credential helper. Never invoke it on the UI startup path,
// and neither collect its errors nor let its output exceed a small token budget.
func ghCLIToken(parent context.Context) string {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com")
	cmd.WaitDelay = 250 * time.Millisecond
	hideWindow(cmd)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST", "GH_DEBUG", "GH_PROMPT_DISABLED":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GH_PROMPT_DISABLED=1")
	var out tokenOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || ctx.Err() != nil {
		return ""
	}
	return strings.TrimSpace(out.buf.String())
}

type tokenOutput struct{ buf bytes.Buffer }

func (out *tokenOutput) Write(p []byte) (int, error) {
	if len(p) > 4096-out.buf.Len() {
		return 0, errors.New("credential helper output exceeded limit")
	}
	return out.buf.Write(p)
}

func maskToken(token string) string {
	if token == "" {
		return ""
	}
	if len(token) <= 4 {
		return "••••"
	}
	return "••••••••" + token[len(token)-4:]
}

func tokenSourceLabel(source string) string {
	switch source {
	case tokenSourceKeychain:
		return "系统凭据"
	case tokenSourceDedicatedEnv:
		return "VIBEDECK_GITHUB_TOKEN"
	case tokenSourceGitHubEnv:
		return "GITHUB_TOKEN"
	case tokenSourceGHEnv:
		return "GH_TOKEN"
	case tokenSourceCLI:
		return "GitHub CLI"
	default:
		return "未配置"
	}
}

func isTokenUnauthorized(err error) bool {
	var fetched *fetchError
	return errors.As(err, &fetched) && fetched.Meta.Status == FetchUnauthorized
}
