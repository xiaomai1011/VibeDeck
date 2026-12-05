//go:build !js

package deck

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Native desktop builds inspect the local machine directly. The wasm renderer
// asks its signed desktop host for the same answers instead.

func scanLocalAIRuleFiles(localPath string, firstOnly bool) []AIRuleFile {
	rules := []AIRuleFile{}
	if localPath == "" {
		return rules
	}
	root, err := os.OpenRoot(localPath)
	if err != nil {
		return rules
	}
	defer root.Close()
	for _, name := range rootAIRulePaths {
		if rule, ok := readLocalAIRuleFile(root, name); ok {
			rules = append(rules, rule)
			if firstOnly {
				return rules
			}
		}
	}
	for _, dir := range aiRuleDirectories {
		if !isAIRuleDirectory(root, dir) {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			continue
		}
		found := 0
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !isAIRuleName(entry.Name()) {
				continue
			}
			if rule, ok := readLocalAIRuleFile(root, path.Join(dir, entry.Name())); ok {
				rules = append(rules, rule)
				if firstOnly {
					return rules
				}
				found++
				if found == maxAIRulesPerDirectory {
					break
				}
			}
		}
	}
	return rules
}

func isAIRuleDirectory(root *os.Root, dir string) bool {
	for ; dir != "."; dir = path.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func readLocalAIRuleFile(root *os.Root, name string) (AIRuleFile, bool) {
	if !isAIRuleDirectory(root, path.Dir(name)) {
		return AIRuleFile{}, false
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return AIRuleFile{}, false
	}
	file, err := root.Open(name)
	if err != nil {
		return AIRuleFile{}, false
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return AIRuleFile{}, false
	}
	// Allow one complete rune past the byte limit to distinguish a split rune
	// from invalid UTF-8 at the truncation boundary.
	data, err := io.ReadAll(io.LimitReader(file, maxAIRuleBytes+utf8.UTFMax))
	if err != nil {
		return AIRuleFile{}, false
	}
	end := min(len(data), maxAIRuleBytes)
	for end < len(data) && end > 0 && !utf8.RuneStart(data[end]) {
		end--
	}
	if end < maxAIRuleBytes && end < len(data) {
		r, size := utf8.DecodeRune(data[end:])
		if r == utf8.RuneError && size == 1 || end+size <= maxAIRuleBytes {
			return AIRuleFile{}, false
		}
	}
	content := data[:end]
	if !utf8.Valid(content) || bytes.IndexFunc(content, func(r rune) bool {
		return r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0x7f
	}) >= 0 {
		return AIRuleFile{}, false
	}
	return AIRuleFile{Path: name, Name: path.Base(name), Source: "local", Content: string(content), Truncated: len(data) > maxAIRuleBytes}, true
}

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
