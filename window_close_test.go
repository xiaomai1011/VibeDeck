package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCloseActionCanonicalValueIsBackwardCompatible(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings Settings
		want     string
	}{
		{name: "brand-new workspace", settings: Settings{}, want: closeActionExit},
		{name: "legacy tray preference", settings: Settings{CloseToTray: true}, want: closeActionTray},
		{name: "explicit action wins", settings: Settings{CloseAction: "ask", CloseToTray: true}, want: closeActionAsk},
		{name: "padded and mixed case", settings: Settings{CloseAction: "  TRAY "}, want: closeActionTray},
		{name: "unknown falls back to legacy off", settings: Settings{CloseAction: "minimize"}, want: closeActionExit},
		{name: "unknown falls back to legacy on", settings: Settings{CloseAction: "minimize", CloseToTray: true}, want: closeActionTray},
		{name: "blank action", settings: Settings{CloseAction: "   "}, want: closeActionExit},
	} {
		if got := tc.settings.closeAction(); got != tc.want {
			t.Errorf("%s: closeAction() = %q, want %q", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct{ in, want string }{
		{in: "ask", want: closeActionAsk},
		{in: "  ASK ", want: closeActionAsk},
		{in: "Tray", want: closeActionTray},
		{in: "Exit", want: closeActionExit},
		{in: "", want: ""},
		{in: "   ", want: ""},
		{in: "minimize", want: ""},
	} {
		settings := Settings{CloseAction: tc.in}
		sanitizeCloseAction(&settings)
		if settings.CloseAction != tc.want {
			t.Errorf("sanitizeCloseAction(%q) = %q, want %q", tc.in, settings.CloseAction, tc.want)
		}
	}
	for _, action := range []string{"ask", "tray", "exit", " TRAY "} {
		if _, err := normalizeCloseAction(action); err != nil {
			t.Errorf("normalizeCloseAction(%q) = %v", action, err)
		}
	}
	for _, action := range []string{"", "minimize", "trayy", "hide"} {
		if _, err := normalizeCloseAction(action); !errors.Is(err, errCloseActionUnsupported) || err.Error() != "不支持的关闭方式" {
			t.Errorf("normalizeCloseAction(%q) error = %v", action, err)
		}
	}
}

func TestWorkspaceLoadSanitizesUnknownCloseAction(t *testing.T) {
	state, _, err := decodeWorkspace([]byte(`{"version":2,"user":{},"settings":{"username":"fixture","closeAction":"  Minimize "},"projects":[]}`))
	if err != nil {
		t.Fatalf("unknown close action blocked startup: %v", err)
	}
	if state.Settings.CloseAction != "" || state.Settings.closeAction() != closeActionExit {
		t.Fatalf("unknown close action was kept: %+v", state.Settings)
	}
	state, _, err = decodeWorkspace([]byte(`{"version":2,"user":{},"settings":{"username":"fixture","closeAction":"  ASK "},"projects":[]}`))
	if err != nil || state.Settings.CloseAction != closeActionAsk {
		t.Fatalf("known close action was not canonicalized: %+v, %v", state.Settings, err)
	}
	state, _, err = decodeWorkspace([]byte(`{"version":1,"projects":[],"settings":{"username":"fixture","closeToTray":true}}`))
	if err != nil || state.Settings.closeAction() != closeActionTray {
		t.Fatalf("legacy workspace lost close-to-tray: %+v, %v", state.Settings, err)
	}
	normalized := &appState{Settings: Settings{CloseAction: "  EXIT "}}
	normalizeState(normalized)
	if normalized.Settings.CloseAction != closeActionExit {
		t.Fatalf("normalizeState kept a non-canonical action: %q", normalized.Settings.CloseAction)
	}
}

func TestSetCloseActionPersistsOnlyCloseBehavior(t *testing.T) {
	if !canCloseToTray() {
		t.Skip("window close preference")
	}
	dir := t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json", `{"version":1,"projects":[]}`)
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	if view := s.settingsViewLocked(); view.CloseAction != closeActionExit || view.CloseToTray || !view.CanCloseToTray {
		t.Fatalf("default view = %+v", view)
	}
	s.mu.Lock()
	before := s.state.Settings
	s.mu.Unlock()

	// An invalid value is rejected before anything is written.
	if _, err := s.SetCloseAction("minimize"); !errors.Is(err, errCloseActionUnsupported) {
		t.Fatalf("unknown action error = %v", err)
	}
	s.mu.Lock()
	unchanged := s.state.Settings
	s.mu.Unlock()
	if unchanged != before {
		t.Fatalf("invalid action changed the settings: %+v", unchanged)
	}

	// Re-selecting the default still persists the canonical value, so an
	// explicit choice never depends on the legacy fallback later.
	if _, err := s.SetCloseAction("exit"); err != nil {
		t.Fatal(err)
	}
	stored, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || stored.Settings.CloseAction != closeActionExit {
		t.Fatalf("explicit default behavior was not persisted: %+v, %v", stored.Settings, err)
	}

	view, err := s.SetCloseAction(" TRAY ")
	if err != nil {
		t.Fatal(err)
	}
	if view.CloseAction != closeActionTray || !view.CloseToTray || !s.closeToTrayEnabled.Load() {
		t.Fatalf("tray view = %+v", view)
	}
	s.mu.Lock()
	after := s.state.Settings
	s.mu.Unlock()
	want := before
	want.CloseAction, want.CloseToTray = closeActionTray, true
	if after != want {
		t.Fatalf("only the close behavior should change:\n got %+v\nwant %+v", after, want)
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || loaded.Settings.CloseAction != closeActionTray || !loaded.Settings.CloseToTray {
		t.Fatalf("stored tray behavior = %+v, %v", loaded.Settings, err)
	}

	// "ask" keeps the legacy checkbox off while preserving the explicit action.
	view, err = s.SetCloseAction("ask")
	if err != nil {
		t.Fatal(err)
	}
	if view.CloseAction != closeActionAsk || view.CloseToTray || s.closeToTrayEnabled.Load() {
		t.Fatalf("ask view = %+v", view)
	}
	loaded, _, err = decodeWorkspace(workspaceBytes(t, path))
	if err != nil || loaded.Settings.CloseAction != closeActionAsk || loaded.Settings.CloseToTray {
		t.Fatalf("stored ask behavior = %+v, %v", loaded.Settings, err)
	}

	view, err = s.SetCloseAction("exit")
	if err != nil {
		t.Fatal(err)
	}
	if view.CloseAction != closeActionExit || view.CloseToTray || s.closeToTrayEnabled.Load() {
		t.Fatalf("exit view = %+v", view)
	}
	loaded, _, err = decodeWorkspace(workspaceBytes(t, path))
	if err != nil || loaded.Settings.CloseAction != closeActionExit || loaded.Settings.CloseToTray {
		t.Fatalf("stored exit behavior = %+v, %v", loaded.Settings, err)
	}
}

func TestSetCloseActionRollsBackFailedSave(t *testing.T) {
	if !canCloseToTray() {
		t.Skip("window close preference")
	}
	dir := t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json", `{"version":1,"projects":[]}`)
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	if _, err := s.SetCloseAction("ask"); err != nil {
		t.Fatal(err)
	}
	before := workspaceBytes(t, path)
	s.store.saveOps.rename = rejectFixtureWorkspaceRename
	if _, err := s.SetCloseAction("tray"); !errors.Is(err, errFixtureWorkspaceRename) {
		t.Fatalf("expected replacement error, got %v", err)
	}
	s.mu.Lock()
	stored := s.state.Settings
	s.mu.Unlock()
	if stored.CloseAction != closeActionAsk || stored.CloseToTray || s.closeToTrayEnabled.Load() {
		t.Fatalf("failed save published a close behavior: %+v", stored)
	}
	if !bytes.Equal(workspaceBytes(t, path), before) {
		t.Fatal("failed save rewrote the workspace")
	}
	s.store.saveOps.rename = nil
	if _, err := s.SetCloseAction("tray"); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || loaded.Settings.CloseAction != closeActionTray || !loaded.Settings.CloseToTray {
		t.Fatalf("saved behavior = %+v, %v", loaded.Settings, err)
	}
}

func TestSetCloseActionRejectsInvalidPreviewAndReadOnly(t *testing.T) {
	// Validation runs before the environment checks, so this is platform-neutral.
	if _, err := (&Service{isolatedPreview: true}).SetCloseAction("minimize"); !errors.Is(err, errCloseActionUnsupported) {
		t.Fatalf("invalid action error = %v", err)
	}
	if _, err := (&Service{isolatedPreview: true}).SetCloseAction("ask"); err == nil || err.Error() != "离线预览不支持配置关闭方式" {
		t.Fatalf("isolated preview error = %v", err)
	}
	if _, err := (&Service{}).SetCloseAction("ask"); err == nil || err.Error() != "工作区还没有加载完成" {
		t.Fatalf("unloaded workspace error = %v", err)
	}
	dir := t.TempDir()
	putWorkspace(t, dir, "vibedeck.json", `{"version":1,"projects":[]}`)
	writer := &Service{}
	if err := writer.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.closeWorkspace() })
	// The writability check precedes the platform check, so read-only stays
	// testable on every platform.
	reader := &Service{}
	if err := reader.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.closeWorkspace() })
	if _, err := reader.SetCloseAction("tray"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only save error = %v", err)
	}
	if view := reader.settingsViewLocked(); view.CloseAction != closeActionExit || view.CloseToTray {
		t.Fatalf("read-only open lost the stored behavior: %+v", view)
	}
	if !canCloseToTray() {
		if _, err := writer.SetCloseAction("ask"); err == nil || !strings.Contains(err.Error(), "不支持") {
			t.Fatalf("unsupported platform error = %v", err)
		}
	}
}

func TestSetCloseActionStaysCompatibleWithSetCloseToTray(t *testing.T) {
	if !canCloseToTray() {
		t.Skip("window close preference")
	}
	dir := t.TempDir()
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	if err := s.SetCloseToTray(true); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	stored := s.state.Settings
	s.mu.Unlock()
	if stored.CloseAction != closeActionTray || !stored.CloseToTray {
		t.Fatalf("SetCloseToTray(true) stored %+v", stored)
	}
	if view := s.settingsViewLocked(); view.CloseAction != closeActionTray || !view.CloseToTray || !s.closeToTrayEnabled.Load() {
		t.Fatalf("view after SetCloseToTray(true) = %+v", view)
	}
	if err := s.SetCloseToTray(false); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	stored = s.state.Settings
	s.mu.Unlock()
	if stored.CloseAction != closeActionExit || stored.CloseToTray {
		t.Fatalf("SetCloseToTray(false) stored %+v", stored)
	}
	if view := s.settingsViewLocked(); view.CloseAction != closeActionExit || view.CloseToTray || s.closeToTrayEnabled.Load() {
		t.Fatalf("view after SetCloseToTray(false) = %+v", view)
	}
}

func TestCloseActionIsNotPortable(t *testing.T) {
	state := &State{
		Projects: []*Project{},
		Settings: Settings{Username: "example", CloseToTray: true, CloseAction: closeActionAsk},
	}
	exported, err := encodeWorkspaceExport(state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"closeAction", "closeToTray"} {
		if bytes.Contains(exported, []byte(`"`+key+`"`)) {
			t.Fatalf("export included the local preference %q: %s", key, exported)
		}
	}
	smuggled := strings.Replace(string(exported), `"username": "example"`,
		`"username": "example", "closeAction": "tray", "closeToTray": true`, 1)
	if smuggled == string(exported) {
		t.Fatal("export fixture did not contain the username to patch")
	}
	imported, err := decodeWorkspaceExport([]byte(smuggled))
	if err != nil {
		t.Fatal(err)
	}
	if imported.Settings.CloseAction != "" || imported.Settings.CloseToTray {
		t.Fatalf("import adopted another machine's close behavior: %+v", imported.Settings)
	}
}

func TestImportPreservesCurrentCloseAction(t *testing.T) {
	ctx := context.Background()
	dir, in := t.TempDir(), t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json",
		`{"version":2,"user":{},"settings":{"username":"fixture","closeAction":"ask","closeToTray":false},"projects":[{"id":11,"github":{"name":"original"},"content":{},"manual":{"stage":"building"},"sync":{}}]}`)
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	next := &State{
		Projects: []*Project{{ID: 21, Name: "replacement", Stage: StageIdea}},
		Settings: Settings{Username: "another", CloseToTray: true, CloseAction: closeActionTray},
	}
	data, err := encodeWorkspaceExport(next, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	file := putWorkspace(t, in, "export.json", string(data))
	preview, err := s.previewImportFile(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmImport(ctx, preview.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Projects) != 1 || s.state.Projects[0].ID != 21 {
		t.Fatalf("import did not replace the workspace: %+v", s.state.Projects)
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Settings.CloseAction != closeActionAsk || loaded.Settings.CloseToTray {
		t.Fatalf("import replaced this machine's close behavior: %+v", loaded.Settings)
	}
	if loaded.Settings.Username != "another" {
		t.Fatalf("import did not adopt the portable username: %+v", loaded.Settings)
	}
	if view := s.settingsViewLocked(); view.CloseAction != closeActionAsk || view.CloseToTray {
		t.Fatalf("view after import = %+v", view)
	}
}
