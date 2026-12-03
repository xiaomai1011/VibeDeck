//go:build windows

package deck

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// fakeLookPath reports only the named tools, standing in for PATH.
func fakeLookPath(names ...string) func(string) (string, error) {
	available := make(map[string]bool, len(names))
	for _, name := range names {
		available[name] = true
	}
	return func(name string) (string, error) {
		if available[name] {
			return `C:\fake\` + name, nil
		}
		return "", errors.New("not found in PATH: " + name)
	}
}

func commandLine(cmd *exec.Cmd) string {
	return strings.Join(cmd.Args, " ")
}

func TestLocalLaunchFolderUsesExplorer(t *testing.T) {
	dir := t.TempDir()
	cmd, err := localLaunchCommand("folder", dir, "", "", fakeLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if commandLine(cmd) != "explorer.exe "+dir {
		t.Fatalf("folder command = %q", commandLine(cmd))
	}
	if _, err := localLaunchCommand("shell", dir, "", "", fakeLookPath()); err == nil || err.Error() != "不支持的打开方式" {
		t.Fatalf("unknown target error = %v", err)
	}
}

func TestLocalLaunchExplicitTerminals(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		terminal string
		path     func(string) (string, error)
		want     string
		missing  string
	}{
		{terminal: "wt", path: fakeLookPath("wt.exe"), want: "C:\\fake\\wt.exe -d " + dir, missing: "wt.exe"},
		{terminal: "pwsh", path: fakeLookPath("pwsh.exe"), want: "C:\\fake\\pwsh.exe -NoExit", missing: "pwsh.exe"},
		{terminal: "powershell", path: fakeLookPath("powershell.exe"), want: "C:\\fake\\powershell.exe -NoExit"},
		{terminal: "powershell", path: fakeLookPath(), want: "powershell.exe -NoExit"},
		{terminal: "cmd", path: fakeLookPath("cmd.exe"), want: "C:\\fake\\cmd.exe /K"},
		{terminal: "cmd", path: fakeLookPath(), want: "cmd.exe /K"},
	} {
		cmd, err := localLaunchCommand("terminal", dir, "", tc.terminal, tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.terminal, err)
		}
		if commandLine(cmd) != tc.want {
			t.Fatalf("%s command = %q, want %q", tc.terminal, commandLine(cmd), tc.want)
		}
		if cmd.Dir != dir {
			t.Fatalf("%s started in %q, want %q", tc.terminal, cmd.Dir, dir)
		}
		if tc.missing != "" {
			if _, err := localLaunchCommand("terminal", dir, "", tc.terminal, fakeLookPath()); err == nil || !strings.Contains(err.Error(), tc.missing) {
				t.Fatalf("%s without PATH entry: %v", tc.terminal, err)
			}
		}
	}
}

func TestLocalLaunchAutoTerminalOrder(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		path func(string) (string, error)
		want string
	}{
		{name: "wt", path: fakeLookPath("wt.exe", "pwsh.exe", "powershell.exe"), want: "C:\\fake\\wt.exe -d " + dir},
		{name: "pwsh", path: fakeLookPath("pwsh.exe", "powershell.exe"), want: "C:\\fake\\pwsh.exe -NoExit"},
		{name: "powershell", path: fakeLookPath("powershell.exe"), want: "C:\\fake\\powershell.exe -NoExit"},
		{name: "none", path: fakeLookPath(), want: "powershell.exe -NoExit"},
	} {
		for _, terminal := range []string{"", localToolAuto} {
			cmd, err := localLaunchCommand("terminal", dir, "", terminal, tc.path)
			if err != nil {
				t.Fatalf("%s (%q): %v", tc.name, terminal, err)
			}
			if commandLine(cmd) != tc.want {
				t.Fatalf("%s (%q) command = %q, want %q", tc.name, terminal, commandLine(cmd), tc.want)
			}
			if cmd.Dir != dir {
				t.Fatalf("%s started in %q, want %q", tc.name, cmd.Dir, dir)
			}
		}
	}
}

func TestLocalLaunchExplicitEditors(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		editor  string
		path    func(string) (string, error)
		want    string
		missing string
	}{
		{editor: "code", path: fakeLookPath("code.cmd", "code"), want: "C:\\fake\\code.cmd " + dir, missing: "VS Code"},
		{editor: "code", path: fakeLookPath("code"), want: "C:\\fake\\code " + dir},
		{editor: "cursor", path: fakeLookPath("cursor.cmd"), want: "C:\\fake\\cursor.cmd " + dir, missing: "Cursor"},
		{editor: "cursor", path: fakeLookPath("cursor"), want: "C:\\fake\\cursor " + dir},
		{editor: "windsurf", path: fakeLookPath("windsurf.cmd"), want: "C:\\fake\\windsurf.cmd " + dir, missing: "Windsurf"},
		{editor: "antigravity", path: fakeLookPath("antigravity"), want: "C:\\fake\\antigravity " + dir, missing: "Antigravity"},
		{editor: "trae", path: fakeLookPath("trae.cmd", "trae"), want: "C:\\fake\\trae.cmd " + dir, missing: "Trae"},
	} {
		cmd, err := localLaunchCommand("editor", dir, tc.editor, "", tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.editor, err)
		}
		if commandLine(cmd) != tc.want {
			t.Fatalf("%s command = %q, want %q", tc.editor, commandLine(cmd), tc.want)
		}
		// A .cmd shim must not flash a console window for the editor launch.
		if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow {
			t.Fatalf("%s did not hide the launcher console", tc.editor)
		}
		if tc.missing != "" {
			_, err := localLaunchCommand("editor", dir, tc.editor, "", fakeLookPath())
			if err == nil || !strings.Contains(err.Error(), tc.missing) || !strings.Contains(err.Error(), "PATH") {
				t.Fatalf("%s without PATH entry: %v", tc.editor, err)
			}
		}
		// A requested editor ignores the other editors even when they exist.
		if cmd, err := localLaunchCommand("editor", dir, tc.editor, "", fakeLookPath("code.cmd", "cursor.cmd", "windsurf.cmd", "antigravity.cmd", "trae.cmd")); err != nil {
			t.Fatalf("%s with every editor installed: %v", tc.editor, err)
		} else if !strings.Contains(commandLine(cmd), tc.editor) {
			t.Fatalf("%s launched %q", tc.editor, commandLine(cmd))
		}
	}
	if _, err := localLaunchCommand("editor", dir, "vim", "", fakeLookPath("code.cmd")); err == nil || !strings.Contains(err.Error(), "编辑器") {
		t.Fatalf("unknown editor error = %v", err)
	}
}

func TestLocalLaunchAutoEditorOrder(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		path func(string) (string, error)
		want string
	}{
		{name: "code", path: fakeLookPath("code.cmd", "cursor.cmd", "windsurf.cmd", "antigravity.cmd", "trae.cmd"), want: "C:\\fake\\code.cmd " + dir},
		{name: "cursor", path: fakeLookPath("cursor.cmd", "windsurf.cmd", "trae.cmd"), want: "C:\\fake\\cursor.cmd " + dir},
		{name: "windsurf", path: fakeLookPath("windsurf", "antigravity.cmd"), want: "C:\\fake\\windsurf " + dir},
		{name: "antigravity", path: fakeLookPath("antigravity.cmd", "trae.cmd"), want: "C:\\fake\\antigravity.cmd " + dir},
		{name: "trae", path: fakeLookPath("trae"), want: "C:\\fake\\trae " + dir},
	} {
		for _, editor := range []string{"", localToolAuto} {
			cmd, err := localLaunchCommand("editor", dir, editor, "", tc.path)
			if err != nil {
				t.Fatalf("%s (%q): %v", tc.name, editor, err)
			}
			if commandLine(cmd) != tc.want {
				t.Fatalf("%s (%q) command = %q, want %q", tc.name, editor, commandLine(cmd), tc.want)
			}
			if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow {
				t.Fatalf("%s did not hide the launcher console", tc.name)
			}
		}
	}
	_, err := localLaunchCommand("editor", dir, "", "", fakeLookPath())
	if err == nil || !strings.Contains(err.Error(), "PATH") || !strings.Contains(err.Error(), "Trae") {
		t.Fatalf("missing every editor error = %v", err)
	}
}
