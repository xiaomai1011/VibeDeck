package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The preferred editor and terminal are this machine's choices. They live in
// the workspace file beside the tray preference, but never travel with an
// export, an import, or a sync: another machine resolves its own tools.
const (
	localToolAuto          = "auto"
	localToolsPreviewError = "离线预览不支持配置本地工具偏好"
)

var (
	preferredEditorOptions   = []string{"code", "cursor", "windsurf", "antigravity", "trae"}
	preferredTerminalOptions = []string{"wt", "pwsh", "powershell", "cmd"}
)

// normalizePreferredEditor maps one renderer-supplied editor name to its
// canonical stored form. "auto", an empty value, and mixed case all resolve;
// anything else is rejected instead of silently launching a wrong program.
func normalizePreferredEditor(value string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" || normalized == localToolAuto {
		return "", nil
	}
	if slices.Contains(preferredEditorOptions, normalized) {
		return normalized, nil
	}
	return "", fmt.Errorf("不支持的编辑器偏好 %q，请选择：%s", limitText(normalized, 32), localToolOptions(preferredEditorOptions))
}

// normalizePreferredTerminal is the terminal counterpart of
// normalizePreferredEditor.
func normalizePreferredTerminal(value string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" || normalized == localToolAuto {
		return "", nil
	}
	if slices.Contains(preferredTerminalOptions, normalized) {
		return normalized, nil
	}
	return "", fmt.Errorf("不支持的终端偏好 %q，请选择：%s", limitText(normalized, 32), localToolOptions(preferredTerminalOptions))
}

func localToolOptions(options []string) string {
	return strings.Join(append([]string{localToolAuto}, options...), "、")
}

// normalizedLocalTools returns the stored preferences with any unknown value
// replaced by "auto", which is what a launcher can act on.
func (settings Settings) normalizedLocalTools() (editor, terminal string) {
	editor, _ = normalizePreferredEditor(settings.PreferredEditor)
	terminal, _ = normalizePreferredTerminal(settings.PreferredTerminal)
	return editor, terminal
}

// sanitizeLocalTools keeps a hand-edited or downgraded workspace loadable: an
// unknown persisted tool name falls back to the default instead of failing the
// whole workspace at startup. Known names are still lowercased and trimmed.
func sanitizeLocalTools(settings *Settings) {
	settings.PreferredEditor, settings.PreferredTerminal = settings.normalizedLocalTools()
}

// localToolView is the canonical value the renderer always receives, so the
// settings UI never has to know that "" means "auto".
func localToolView(normalized string) string {
	if normalized == "" {
		return localToolAuto
	}
	return normalized
}

// SetLocalTools saves this machine's preferred editor and terminal and touches
// nothing else. Like SetCloseToTray it re-reads the committed state under the
// lock, refuses an isolated preview, and only publishes after the atomic save.
func (s *Service) SetLocalTools(editor, terminal string) (SettingsView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isolatedPreview {
		return SettingsView{}, errors.New(localToolsPreviewError)
	}
	if s.state == nil {
		return SettingsView{}, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		return SettingsView{}, err
	}
	normalizedEditor, err := normalizePreferredEditor(editor)
	if err != nil {
		return SettingsView{}, err
	}
	normalizedTerminal, err := normalizePreferredTerminal(terminal)
	if err != nil {
		return SettingsView{}, err
	}
	if s.state.Settings.PreferredEditor == normalizedEditor && s.state.Settings.PreferredTerminal == normalizedTerminal {
		return s.settingsViewLocked(), nil
	}
	next := *s.state
	next.Settings.PreferredEditor = normalizedEditor
	next.Settings.PreferredTerminal = normalizedTerminal
	if err := s.commitStateLocked(&next); err != nil {
		return SettingsView{}, fmt.Errorf("保存本地工具偏好失败：%w", err)
	}
	return s.settingsViewLocked(), nil
}
