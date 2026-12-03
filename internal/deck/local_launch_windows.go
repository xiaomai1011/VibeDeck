//go:build windows

package deck

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// localEditor is one editor the launcher knows, in automatic-probe order.
type localEditor struct {
	name       string
	label      string
	candidates []string
}

var localEditors = []localEditor{
	{name: "code", label: "VS Code", candidates: []string{"code.cmd", "code"}},
	{name: "cursor", label: "Cursor", candidates: []string{"cursor.cmd", "cursor"}},
	{name: "windsurf", label: "Windsurf", candidates: []string{"windsurf.cmd", "windsurf"}},
	{name: "antigravity", label: "Antigravity", candidates: []string{"antigravity.cmd", "antigravity"}},
	{name: "trae", label: "Trae", candidates: []string{"trae.cmd", "trae"}},
}

// openLocalTarget starts a fixed program for an already-validated directory.
// The preferred editor and terminal come from this machine's settings; "" and
// "auto" both mean "pick the first tool available in PATH".
func openLocalTarget(target, path, preferredEditor, preferredTerminal string) error {
	cmd, err := localLaunchCommand(target, path, preferredEditor, preferredTerminal, exec.LookPath)
	if err != nil {
		return err
	}
	return startLocalCommand(cmd)
}

// localLaunchCommand resolves a target to the exact command that would run,
// without starting anything, so the selection rules are testable without a
// desktop session or an installed editor.
func localLaunchCommand(target, path, preferredEditor, preferredTerminal string, lookPath func(string) (string, error)) (*exec.Cmd, error) {
	switch target {
	case "folder":
		return exec.Command("explorer.exe", path), nil
	case "terminal":
		return terminalLaunchCommand(path, preferredTerminal, lookPath)
	case "editor":
		return editorLaunchCommand(path, preferredEditor, lookPath)
	default:
		return nil, errors.New("不支持的打开方式")
	}
}

// resolveTool returns the first candidate PATH actually provides.
func resolveTool(lookPath func(string) (string, error), candidates ...string) (string, bool) {
	for _, candidate := range candidates {
		if bin, err := lookPath(candidate); err == nil && bin != "" {
			return bin, true
		}
	}
	return "", false
}

// shellDirectoryCommand opens a shell already in the project directory. Both
// the process working directory and the shell's own argument carry the path.
func shellDirectoryCommand(bin, dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	return cmd
}

func terminalLaunchCommand(path, terminal string, lookPath func(string) (string, error)) (*exec.Cmd, error) {
	switch terminal {
	case "wt":
		bin, ok := resolveTool(lookPath, "wt.exe")
		if !ok {
			return nil, errors.New("未找到 Windows Terminal（wt.exe），请先安装并加入 PATH，或在设置中选择其他终端")
		}
		return shellDirectoryCommand(bin, path, "-d", path), nil
	case "pwsh":
		bin, ok := resolveTool(lookPath, "pwsh.exe")
		if !ok {
			return nil, errors.New("未找到 PowerShell 7（pwsh.exe），请先安装并加入 PATH，或在设置中选择其他终端")
		}
		return shellDirectoryCommand(bin, path, "-NoExit"), nil
	case "powershell":
		return shellDirectoryCommand(shellPath(lookPath, "powershell.exe"), path, "-NoExit"), nil
	case "cmd":
		return shellDirectoryCommand(shellPath(lookPath, "cmd.exe"), path, "/K"), nil
	default: // "" and "auto"
		return autoTerminalCommand(path, lookPath)
	}
}

// shellPath accepts the plain executable name when LookPath cannot find it:
// Windows always ships powershell.exe and cmd.exe, and starting them by name
// still works while reporting a clearer failure if the system is broken.
func shellPath(lookPath func(string) (string, error), name string) string {
	if bin, ok := resolveTool(lookPath, name); ok {
		return bin
	}
	return name
}

// autoTerminalCommand prefers Windows Terminal, then PowerShell 7, then the
// Windows PowerShell every supported install has.
func autoTerminalCommand(path string, lookPath func(string) (string, error)) (*exec.Cmd, error) {
	if bin, ok := resolveTool(lookPath, "wt.exe"); ok {
		return shellDirectoryCommand(bin, path, "-d", path), nil
	}
	if bin, ok := resolveTool(lookPath, "pwsh.exe"); ok {
		return shellDirectoryCommand(bin, path, "-NoExit"), nil
	}
	return shellDirectoryCommand(shellPath(lookPath, "powershell.exe"), path, "-NoExit"), nil
}

func editorLaunchCommand(path, editor string, lookPath func(string) (string, error)) (*exec.Cmd, error) {
	order := localEditors
	if editor != "" && editor != localToolAuto {
		order = nil
		for _, candidate := range localEditors {
			if candidate.name == editor {
				order = []localEditor{candidate}
				break
			}
		}
		if len(order) == 0 {
			return nil, fmt.Errorf("不支持的编辑器偏好 %q，请选择：%s", editor, localToolOptions(preferredEditorOptions))
		}
	}
	for _, candidate := range order {
		if bin, ok := resolveTool(lookPath, candidate.candidates...); ok {
			return editorCommand(bin, path), nil
		}
	}
	if len(order) == 1 {
		return nil, fmt.Errorf("未找到 %s 命令行工具（%s），请先安装并加入 PATH", order[0].label, strings.Join(order[0].candidates, " / "))
	}
	labels := make([]string, len(order))
	for i, candidate := range order {
		labels[i] = candidate.label
	}
	return nil, fmt.Errorf("未找到 %s 命令行工具，请先安装并加入 PATH", strings.Join(labels, "、"))
}

// editorCommand hides only the console window of a .cmd shim; the editor's own
// window is separate and still appears.
func editorCommand(bin, path string) *exec.Cmd {
	cmd := exec.Command(bin, path)
	hideWindow(cmd)
	return cmd
}

func startLocalCommand(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
