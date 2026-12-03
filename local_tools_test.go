package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeLocalToolPreferences(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{in: "", want: ""},
		{in: "auto", want: ""},
		{in: " AUTO ", want: ""},
		{in: "code", want: "code"},
		{in: "  Cursor ", want: "cursor"},
		{in: "Windsurf", want: "windsurf"},
		{in: "antigravity", want: "antigravity"},
		{in: "TRAE", want: "trae"},
	} {
		if got, err := normalizePreferredEditor(tc.in); err != nil || got != tc.want {
			t.Errorf("normalizePreferredEditor(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, tc := range []struct{ in, want string }{
		{in: "", want: ""},
		{in: "Auto", want: ""},
		{in: "wt", want: "wt"},
		{in: " PWSH ", want: "pwsh"},
		{in: "PowerShell", want: "powershell"},
		{in: "CMD", want: "cmd"},
	} {
		if got, err := normalizePreferredTerminal(tc.in); err != nil || got != tc.want {
			t.Errorf("normalizePreferredTerminal(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		value  string
		editor bool
		field  string
	}{
		{value: "vim", editor: true, field: "编辑器"},
		{value: "vscode", editor: true, field: "编辑器"},
		{value: "bash", field: "终端"},
		{value: "wt.exe", field: "终端"},
		{value: strings.Repeat("x", 200), field: "终端"},
	} {
		var err error
		if tc.editor {
			_, err = normalizePreferredEditor(tc.value)
		} else {
			_, err = normalizePreferredTerminal(tc.value)
		}
		if err == nil || !strings.Contains(err.Error(), tc.field) || !strings.Contains(err.Error(), "请选择") {
			t.Errorf("invalid %q was not rejected with a clear Chinese error: %v", tc.value, err)
		}
	}
	// Unknown persisted values degrade to "auto" instead of blocking startup.
	settings := Settings{PreferredEditor: "  Vim ", PreferredTerminal: "BASH"}
	if editor, terminal := settings.normalizedLocalTools(); editor != "" || terminal != "" {
		t.Fatalf("unknown persisted tools were kept: %q, %q", editor, terminal)
	}
	sanitizeLocalTools(&settings)
	if settings.PreferredEditor != "" || settings.PreferredTerminal != "" {
		t.Fatalf("sanitize kept unknown persisted tools: %+v", settings)
	}
	settings = Settings{PreferredEditor: " CURSOR ", PreferredTerminal: "WT"}
	sanitizeLocalTools(&settings)
	if settings.PreferredEditor != "cursor" || settings.PreferredTerminal != "wt" {
		t.Fatalf("known persisted tools were not canonicalized: %+v", settings)
	}
	if localToolView("") != "auto" || localToolView("trae") != "trae" {
		t.Fatal("the settings view does not expose a canonical tool value")
	}
}

func TestSetLocalToolsPersistsOnlyLocalPreferences(t *testing.T) {
	dir := t.TempDir()
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	// The default view is always canonical, so the UI never sees "".
	if view := s.settingsViewLocked(); view.PreferredEditor != "auto" || view.PreferredTerminal != "auto" {
		t.Fatalf("default tool view = %q/%q", view.PreferredEditor, view.PreferredTerminal)
	}
	s.mu.Lock()
	before := s.state.Settings
	s.mu.Unlock()

	// An invalid value is rejected before anything is written.
	if _, err := s.SetLocalTools("vim", "wt"); err == nil || !strings.Contains(err.Error(), "编辑器") {
		t.Fatalf("unknown editor accepted: %v", err)
	}
	if _, err := s.SetLocalTools("cursor", "bash"); err == nil || !strings.Contains(err.Error(), "终端") {
		t.Fatalf("unknown terminal accepted: %v", err)
	}
	if _, err := s.SetLocalTools("cursor", "wt"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	after := s.state.Settings
	s.mu.Unlock()
	want := before
	want.PreferredEditor, want.PreferredTerminal = "cursor", "wt"
	if after != want {
		t.Fatalf("only the local tools should change:\n got %+v\nwant %+v", after, want)
	}
	view, err := s.SetLocalTools(" CURSOR ", "AUTO")
	if err != nil {
		t.Fatal(err)
	}
	if view.PreferredEditor != "cursor" || view.PreferredTerminal != "auto" {
		t.Fatalf("view after save = %q/%q", view.PreferredEditor, view.PreferredTerminal)
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, s.path))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Settings.PreferredEditor != "cursor" || loaded.Settings.PreferredTerminal != "" {
		t.Fatalf("stored tools = %q/%q", loaded.Settings.PreferredEditor, loaded.Settings.PreferredTerminal)
	}
}

func TestSaveSettingsKeepsLocalToolPreferences(t *testing.T) {
	dir := t.TempDir()
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	if _, err := s.SetLocalTools("cursor", "wt"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSettings(SettingsInput{Username: "example", IncludeForks: true, SyncOnStart: true}); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, s.path))
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Settings.SyncOnStart || loaded.Settings.PreferredEditor != "cursor" || loaded.Settings.PreferredTerminal != "wt" {
		t.Fatalf("saving GitHub settings dropped the local tools: %+v", loaded.Settings)
	}
}

func TestSetLocalToolsRollsBackFailedSave(t *testing.T) {
	dir := t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json", `{"version":1,"projects":[]}`)
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	before := workspaceBytes(t, path)
	s.store.saveOps.rename = rejectFixtureWorkspaceRename
	if _, err := s.SetLocalTools("trae", "cmd"); !errors.Is(err, errFixtureWorkspaceRename) {
		t.Fatalf("expected replacement error, got %v", err)
	}
	s.mu.Lock()
	stored := s.state.Settings
	s.mu.Unlock()
	if stored.PreferredEditor != "" || stored.PreferredTerminal != "" {
		t.Fatalf("failed save published a preference: %+v", stored)
	}
	if !bytes.Equal(workspaceBytes(t, path), before) {
		t.Fatal("failed save rewrote the workspace")
	}
	s.store.saveOps.rename = nil
	if _, err := s.SetLocalTools("trae", "cmd"); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || loaded.Settings.PreferredEditor != "trae" || loaded.Settings.PreferredTerminal != "cmd" {
		t.Fatalf("saved tools = %+v, %v", loaded.Settings, err)
	}
}

func TestSetLocalToolsRejectsIsolatedPreviewAndReadOnly(t *testing.T) {
	if _, err := (&Service{isolatedPreview: true}).SetLocalTools("code", "wt"); err == nil || err.Error() != "离线预览不支持配置本地工具偏好" {
		t.Fatalf("isolated preview error = %v", err)
	}
	if _, err := (&Service{}).SetLocalTools("code", "wt"); err == nil || err.Error() != "工作区还没有加载完成" {
		t.Fatalf("unloaded workspace error = %v", err)
	}
	dir := t.TempDir()
	putWorkspace(t, dir, "vibedeck.json", `{"version":1,"projects":[]}`)
	writer := &Service{}
	if err := writer.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.closeWorkspace() })
	if _, err := writer.SetLocalTools("windsurf", "pwsh"); err != nil {
		t.Fatal(err)
	}
	reader := &Service{}
	if err := reader.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.closeWorkspace() })
	if _, err := reader.SetLocalTools("code", "cmd"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only save error = %v", err)
	}
	if view := reader.settingsViewLocked(); view.PreferredEditor != "windsurf" || view.PreferredTerminal != "pwsh" {
		t.Fatalf("read-only open lost the saved tools: %q/%q", view.PreferredEditor, view.PreferredTerminal)
	}
}

func TestLocalToolsSurviveReloadAndV1Migration(t *testing.T) {
	dir := t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json", `{"version":1,"user":{"login":"fixture"},"settings":{"username":"fixture","preferredEditor":"cursor","preferredTerminal":"pwsh"},"projects":[]}`)
	store := openJSONStore(dir, false)
	state, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.Settings.PreferredEditor != "cursor" || state.Settings.PreferredTerminal != "pwsh" {
		t.Fatalf("v1 migration lost the local tools: %+v", state.Settings)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	migrated, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || migrated.Settings.PreferredEditor != "cursor" || migrated.Settings.PreferredTerminal != "pwsh" {
		t.Fatalf("migrated workspace tools = %+v, %v", migrated.Settings, err)
	}
	reopened := openJSONStore(dir, false)
	defer reopened.Close()
	reloaded, err := reopened.Load(context.Background())
	if err != nil || reloaded.Settings.PreferredEditor != "cursor" || reloaded.Settings.PreferredTerminal != "pwsh" {
		t.Fatalf("reload lost the tools: %+v, %v", reloaded, err)
	}
}

func TestLocalToolsUnknownPersistedValuesLoadAsAuto(t *testing.T) {
	for name, body := range map[string]string{
		"v2 workspace": `{"version":2,"user":{},"settings":{"username":"fixture","preferredEditor":"vim","preferredTerminal":"bash"},"projects":[]}`,
		"v1 workspace": `{"version":1,"user":{"login":"fixture"},"settings":{"username":"fixture","preferredEditor":"emacs","preferredTerminal":"fish"},"projects":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := putWorkspace(t, dir, "vibedeck.json", body)
			store := openJSONStore(dir, false)
			defer store.Close()
			state, err := store.Load(context.Background())
			if err != nil {
				t.Fatalf("unknown persisted tools blocked startup: %v", err)
			}
			if state.Settings.PreferredEditor != "" || state.Settings.PreferredTerminal != "" {
				t.Fatalf("unknown persisted tools were kept: %+v", state.Settings)
			}
			if view := (&Service{state: state}).settingsViewLocked(); view.PreferredEditor != "auto" || view.PreferredTerminal != "auto" {
				t.Fatalf("view after sanitizing = %q/%q", view.PreferredEditor, view.PreferredTerminal)
			}
			// The next save must not carry the unknown value forward.
			if err := store.Save(context.Background(), state); err != nil {
				t.Fatal(err)
			}
			saved := string(workspaceBytes(t, path))
			if strings.Contains(saved, `"preferredEditor"`) || strings.Contains(saved, `"preferredTerminal"`) {
				t.Fatalf("save kept an unknown tool preference: %s", saved)
			}
		})
	}
}

func TestLocalToolsAreNotPortable(t *testing.T) {
	state := &State{Projects: []*Project{}, Settings: Settings{Username: "example", CloseToTray: true, PreferredEditor: "cursor", PreferredTerminal: "wt"}}
	exported, err := encodeWorkspaceExport(state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"preferredEditor", "preferredTerminal", "closeToTray"} {
		if bytes.Contains(exported, []byte(`"`+key+`"`)) {
			t.Fatalf("export included the local preference %q: %s", key, exported)
		}
	}
	smuggled := strings.Replace(string(exported), `"username": "example"`,
		`"username": "example", "preferredEditor": "trae", "preferredTerminal": "cmd"`, 1)
	if smuggled == string(exported) {
		t.Fatal("export fixture did not contain the username to patch")
	}
	imported, err := decodeWorkspaceExport([]byte(smuggled))
	if err != nil {
		t.Fatal(err)
	}
	if imported.Settings.PreferredEditor != "" || imported.Settings.PreferredTerminal != "" {
		t.Fatalf("import adopted another machine's tools: %+v", imported.Settings)
	}
}

func TestImportPreservesLocalToolPreferences(t *testing.T) {
	ctx := context.Background()
	dir, in := t.TempDir(), t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json",
		`{"version":2,"user":{},"settings":{"username":"fixture","preferredEditor":"cursor","preferredTerminal":"wt"},"projects":[{"id":11,"github":{"name":"original"},"content":{},"manual":{"stage":"building"},"sync":{}}]}`)
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	next := &State{
		Projects: []*Project{{ID: 21, Name: "replacement", Stage: StageIdea}},
		Settings: Settings{Username: "another", PreferredEditor: "trae", PreferredTerminal: "cmd"},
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
	if loaded.Settings.PreferredEditor != "cursor" || loaded.Settings.PreferredTerminal != "wt" {
		t.Fatalf("import replaced this machine's tools: %+v", loaded.Settings)
	}
	if loaded.Settings.Username != "another" {
		t.Fatalf("import did not adopt the portable username: %+v", loaded.Settings)
	}
}

func TestOpenLocalTargetPassesCommittedToolPreferences(t *testing.T) {
	dir := t.TempDir()
	s := testSyncService(t, localTestProject(21, "example/local", string(StageBuilding), dir))
	s.mu.Lock()
	s.state.Settings.PreferredEditor, s.state.Settings.PreferredTerminal = "cursor", "wt"
	s.mu.Unlock()
	var launched []string
	s.launchLocalFn = func(target, path, editor, terminal string) error {
		launched = append(launched, strings.Join([]string{target, path, editor, terminal}, "|"))
		return nil
	}
	for _, target := range []string{"folder", "terminal", "editor"} {
		if err := s.OpenLocalTarget(21, target); err != nil {
			t.Fatalf("open %s: %v", target, err)
		}
	}
	want := []string{
		"folder|" + dir + "|cursor|wt",
		"terminal|" + dir + "|cursor|wt",
		"editor|" + dir + "|cursor|wt",
	}
	if strings.Join(launched, "\n") != strings.Join(want, "\n") {
		t.Fatalf("launched = %v, want %v", launched, want)
	}
	// A hand-built state with an unknown value must still launch the default.
	s.mu.Lock()
	s.state.Settings.PreferredEditor = "vim"
	s.mu.Unlock()
	launched = nil
	if err := s.OpenLocalTarget(21, "editor"); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 1 || launched[0] != "editor|"+dir+"||wt" {
		t.Fatalf("unsanitized preference reached the launcher: %v", launched)
	}
}
