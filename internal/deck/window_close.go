package deck

import (
	"errors"
	"fmt"
	"strings"
)

// The window-close preference is local to this machine, like the preferred
// editor and terminal. It is stored beside the legacy CloseToTray flag so a
// workspace written by an older build keeps its exact behavior.
const (
	closeActionAsk  = "ask"
	closeActionTray = "tray"
	closeActionExit = "exit"
)

// errCloseActionUnsupported is the one error the renderer can surface verbatim.
var errCloseActionUnsupported = errors.New("不支持的关闭方式")

// normalizeCloseAction maps a renderer-supplied value to its canonical form.
// Only the three documented actions are accepted; case and padding are noise.
func normalizeCloseAction(action string) (string, error) {
	switch normalized := strings.ToLower(strings.TrimSpace(action)); normalized {
	case closeActionAsk, closeActionTray, closeActionExit:
		return normalized, nil
	}
	return "", errCloseActionUnsupported
}

// sanitizeCloseAction keeps a hand-edited or downgraded workspace loadable:
// unknown values degrade to "unset" so closeAction falls back to the legacy
// CloseToTray flag instead of failing the whole workspace at startup.
func sanitizeCloseAction(settings *Settings) {
	if normalized, err := normalizeCloseAction(settings.CloseAction); err == nil {
		settings.CloseAction = normalized
	} else {
		settings.CloseAction = ""
	}
}

// closeAction is the backward-compatible canonical getter. An explicit action
// always wins; otherwise the pre-CloseAction workspace flag decides. A new
// workspace (CloseToTray false, CloseAction empty) therefore stays "exit".
func (settings Settings) closeAction() string {
	normalized, err := normalizeCloseAction(settings.CloseAction)
	if err == nil {
		return normalized
	}
	if settings.CloseToTray {
		return closeActionTray
	}
	return closeActionExit
}

// SetCloseAction saves this machine's window-close preference and touches
// nothing else. Like SetCloseToTray it re-reads the committed state under the
// lock and only publishes after the atomic save.
func (s *Service) SetCloseAction(action string) (SettingsView, error) {
	canonical, err := normalizeCloseAction(action)
	if err != nil {
		return SettingsView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isolatedPreview {
		return SettingsView{}, errors.New("离线预览不支持配置关闭方式")
	}
	if s.state == nil {
		return SettingsView{}, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		return SettingsView{}, err
	}
	if !canCloseToTray() {
		return SettingsView{}, errors.New("当前平台不支持关闭到系统托盘")
	}
	tray := canonical == closeActionTray
	next := *s.state
	next.Settings.CloseAction = canonical
	next.Settings.CloseToTray = tray
	if err := s.commitStateLocked(&next); err != nil {
		return SettingsView{}, fmt.Errorf("保存关闭方式失败：%w", err)
	}
	s.closeToTrayEnabled.Store(tray)
	notifyDesktopCloseAction(canonical)
	return s.settingsViewLocked(), nil
}
