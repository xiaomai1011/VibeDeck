//go:build !js

package deck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDataDir(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "build", "windows-amd64", "VibeDeck.exe")
	portable := filepath.Join(filepath.Dir(exe), "userdata")
	legacy := filepath.Join(root, "userdata")
	loose := filepath.Join(filepath.Dir(exe), "data")
	explicit := filepath.Join(root, "existing workspace")
	envDir := filepath.Join(root, "new dev workspace")
	const workspace = "vibedeck.json"
	for _, dir := range []string{portable, explicit, legacy, loose} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{explicit, legacy, loose} {
		if err := os.WriteFile(filepath.Join(dir, workspace), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := resolveDataDir(nil, "", exe); got != "" || err != nil {
		t.Fatalf("resolveDataDir must ignore empty adjacent userdata, adjacent data and parent userdata; got %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(portable, workspace), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "not a file", workspace), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		args []string
		env  string
		want string
		fail bool
	}{
		{name: "flag over environment and portable", args: []string{"--data-dir", explicit}, env: envDir, want: explicit},
		{name: "environment over portable", env: envDir, want: envDir},
		{name: "portable beside exe", want: portable},
		{name: "explicit missing refuses fallback", args: []string{"--data-dir", envDir}, env: explicit, fail: true},
		{name: "explicit directory instead of JSON refuses fallback", args: []string{"--data-dir", filepath.Join(root, "not a file")}, env: explicit, fail: true},
		{name: "explicit blank refuses fallback", args: []string{"--data-dir="}, env: explicit, fail: true},
		{name: "missing option value refuses fallback", args: []string{"--data-dir"}, env: explicit, fail: true},
		{name: "unexpected args refuse fallback", args: []string{"--data-dir", explicit, "extra"}, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveDataDir(tc.args, tc.env, exe)
			if got != tc.want || (err != nil) != tc.fail {
				t.Fatalf("resolveDataDir = %q, %v; want %q, error=%t", got, err, tc.want, tc.fail)
			}
		})
	}
	if _, err := os.Stat(envDir); !os.IsNotExist(err) {
		t.Fatalf("resolving data dir must not create a workspace; stat error = %v", err)
	}
}

func TestWorkspaceLocator(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "candidate")
	exe := filepath.Join(base, "VibeDeck.exe")
	locator := filepath.Join(base, workspaceLocatorName)
	workspace := filepath.Join(root, "测试 workspace")
	for _, dir := range []string{base, workspace} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(workspace, "vibedeck.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, contents string
		fail           bool
	}{
		{name: "relative UTF-8 path with BOM and CRLF", contents: "\uFEFF" + filepath.Join("..", filepath.Base(workspace)) + "\r\n"},
		{name: "absolute path", contents: workspace},
		{name: "empty", contents: "\r\n", fail: true},
		{name: "not an existing workspace", contents: "missing", fail: true},
		{name: "multiple paths", contents: workspace + "\nmisc", fail: true},
		{name: "invalid UTF-8", contents: "\xff" + workspace, fail: true},
		{name: "too large", contents: strings.Repeat(" ", 20*1024) + workspace, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(locator, []byte(tc.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := resolveDataDir(nil, root, exe)
			if tc.fail {
				if got != "" || err == nil || !strings.Contains(err.Error(), workspaceLocatorName) {
					t.Fatalf("an invalid locator must stop without fallback; got %q, %v", got, err)
				}
			} else if err != nil || got != workspace {
				t.Fatalf("locator must win over the environment; got %q, %v; want %q", got, err, workspace)
			}
			if got, err := resolveDataDir([]string{"--data-dir", workspace}, root, exe); err != nil || got != workspace {
				t.Fatalf("explicit workspace must win over the locator; got %q, %v", got, err)
			}
		})
	}
}
