//go:build !js

package deck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Native desktop builds inspect the local machine directly. The wasm renderer
// asks its signed desktop host for the same answers instead.

func platformGHCLIAvailable() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

func platformReadGHCLIToken(ctx context.Context) string {
	return ghCLIToken(ctx)
}

func platformGitStatus(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "status", "--porcelain=v2", "--branch")
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func platformGitOrigin(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, localOriginTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "config", "--get", "remote."+localRepoOriginLabel+".url")
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func normalizeLocalPath(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

// canCloseToTray keeps the native answer: only Windows owns a notification
// area. Headless test builds retain it so the tray tests still exercise the
// stored preference on Windows.
func canCloseToTray() bool { return closeToTraySupported }

// notifyDesktopCloseAction has no desktop host outside the wasm renderer.
func notifyDesktopCloseAction(string) {}

func platformDiscoverSearchRoots() []string {
	var roots []string
	seen := map[string]bool{}
	add := func(dir string) {
		if dir == "" {
			return
		}
		clean := normalizeLocalPath(dir)
		key := strings.ToLower(clean)
		if seen[key] {
			return
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[key] = true
			roots = append(roots, clean)
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		add(filepath.Dir(wd))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, rel := range []string{
			"Projects", "Code", "Dev", "workspace", "Workspace",
			"repos", "GitHub", filepath.Join("source", "repos"),
			"Documents", "Desktop",
		} {
			add(filepath.Join(home, rel))
		}
	}
	return roots
}
