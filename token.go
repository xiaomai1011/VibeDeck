package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const tokenSecretKey = "github-token"

type tokenInfo struct {
	Token  string
	Source string
}

// resolveToken looks for a token in the places a developer would expect:
// the saved credential first, then the usual environment variables, then the
// GitHub CLI. It never fails; an empty token simply means public-only access.
func resolveToken() tokenInfo {
	if saved, err := mygo.Secrets.Get(tokenSecretKey); err == nil {
		if token := strings.TrimSpace(string(saved)); token != "" {
			return tokenInfo{Token: token, Source: "keychain"}
		}
	}
	for _, key := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(key)); token != "" {
			return tokenInfo{Token: token, Source: "environment"}
		}
	}
	if token := ghCLIToken(); token != "" {
		return tokenInfo{Token: token, Source: "gh"}
	}
	return tokenInfo{}
}

func ghCLIToken() string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token")
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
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
	case "keychain":
		return "已保存在系统凭据"
	case "environment":
		return "来自环境变量"
	case "gh":
		return "来自 GitHub CLI"
	default:
		return "未配置"
	}
}
