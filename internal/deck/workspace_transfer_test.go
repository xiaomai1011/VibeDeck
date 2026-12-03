package deck

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const oldWorkspace = `{"version":1,"projects":[{"id":11,"name":"original","stage":"building","notes":"保留旧备注"}],"settings":{"username":"fixture"}}`

func putWorkspace(t *testing.T, dir, name, data string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func workspaceBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestA5MigrationBackupAndNoRewrite(t *testing.T) {
	dir := t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json", oldWorkspace)
	ctx := context.Background()
	store := openJSONStore(dir, false)
	defer store.Close()
	got, err := store.Load(ctx)
	if err != nil || got.Version != dataVersion || got.Projects[0].Notes != "保留旧备注" {
		t.Fatalf("migrate: version or notes lost: %v", err)
	}
	backups, _ := filepath.Glob(path + ".v1.bak-*")
	if len(backups) != 1 || string(workspaceBytes(t, backups[0])) != oldWorkspace {
		t.Fatal("v1 backup differs")
	}
	before := workspaceBytes(t, path)
	if _, version, err := decodeWorkspace(before); err != nil || version != 2 {
		t.Fatalf("invalid written version %d: %v", version, err)
	}
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	more, _ := filepath.Glob(path + ".v1.bak-*")
	if len(more) != 1 || !bytes.Equal(before, workspaceBytes(t, path)) {
		t.Fatal("v2 open rewrote working data")
	}
}

func TestA5FailedAndReadOnlyMigration(t *testing.T) {
	for _, kind := range []string{"locked", "rename failure", "newer"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			body := oldWorkspace
			if kind == "newer" {
				body = `{"version":999,"newerSchema":true}`
			}
			path := putWorkspace(t, dir, "vibedeck.json", body)
			switch kind {
			case "locked":
				lock, err := newDataLock(dir)
				if err != nil {
					t.Fatal(err)
				}
				if err = lock.Acquire(ctx); err != nil {
					t.Fatal(err)
				}
				defer lock.Release()
			}
			store := openJSONStore(dir, false)
			defer store.Close()
			if kind == "rename failure" {
				store.saveOps.rename = rejectFixtureWorkspaceRename
			}
			state, err := store.Load(ctx)
			switch kind {
			case "locked":
				if err != nil || state == nil || len(state.Projects) != 1 || !errors.Is(store.Save(ctx, state), ErrReadOnly) {
					t.Fatalf("locked reader: %v", err)
				}
			case "rename failure":
				if !errors.Is(err, errFixtureWorkspaceRename) || state != nil {
					t.Fatalf("expected migration replacement error, got %v", err)
				}
			case "newer":
				if !errors.Is(err, errNewerWorkspace) {
					t.Fatalf("newer error: %v", err)
				}
			}
			if string(workspaceBytes(t, path)) != body {
				t.Fatal("migration modified original despite failed/locked open")
			}
			backups, _ := filepath.Glob(path + ".v1.bak-*")
			if kind == "rename failure" && (len(backups) != 1 || string(workspaceBytes(t, backups[0])) != body) {
				t.Fatal("failed write lost backup")
			}
			if kind != "rename failure" && len(backups) != 0 {
				t.Fatal("unexpected backup")
			}
		})
	}
}

func TestA5ImportPreviewReplacesOnlyAfterConfirmation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	in := t.TempDir()
	const localWorkspace = `{"version":1,"projects":[{"id":11,"name":"original","stage":"building","notes":"保留旧备注"}],"settings":{"username":"fixture","closeToTray":true}}`
	path := putWorkspace(t, dir, "vibedeck.json", localWorkspace)
	s := &Service{tokenDeps: &tokenPolicyDeps{}}
	defer s.closeWorkspace()
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	before := workspaceBytes(t, path)
	next := &State{Projects: []*Project{{ID: 21, Name: "replacement", Stage: StageIdea}}, Settings: Settings{Username: "another", CloseToTray: true}}
	data, err := encodeWorkspaceExport(next, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(`"closeToTray"`)) {
		t.Fatal("export included a local tray preference")
	}
	file := putWorkspace(t, in, "export.json", string(data))
	oldETag := etagCache{"dummy": {}}
	s.etags = oldETag
	if _, err := s.previewImportFile(ctx, putWorkspace(t, in, "old.json", oldWorkspace)); err == nil {
		t.Fatal("raw legacy import was accepted")
	}
	preview, err := s.previewImportFile(ctx, file)
	if err != nil || preview.ProjectCount != 1 || preview.ID == "" || preview.FileName != "export.json" {
		t.Fatalf("invalid preview: %v", err)
	}
	if err := s.ConfirmImport(ctx, preview.ID, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, workspaceBytes(t, path)) || s.state.Projects[0].ID != 11 || len(s.etags) != 1 {
		t.Fatal("cancel changed the workspace")
	}
	if err := s.ConfirmImport(ctx, preview.ID, true); err == nil {
		t.Fatal("replay accepted")
	}
	preview, err = s.previewImportFile(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveProjectMeta(ProjectMetaInput{ID: 11, Stage: StageBuilding, Pinned: true}); err != nil {
		t.Fatal(err)
	}
	before = workspaceBytes(t, path)
	if err := s.ConfirmImport(ctx, preview.ID, true); err == nil {
		t.Fatal("confirmation over new work was accepted")
	}
	if !bytes.Equal(before, workspaceBytes(t, path)) {
		t.Fatal("stale confirmation changed the workspace")
	}
	preview, err = s.previewImportFile(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmImport(ctx, preview.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Projects) != 1 || s.state.Projects[0].ID != 21 || len(s.etags) != 0 {
		t.Fatal("replacement merged records or kept cache")
	}
	backups, _ := filepath.Glob(path + ".import.bak-*")
	if len(backups) != 1 || !bytes.Equal(before, workspaceBytes(t, backups[0])) {
		t.Fatal("import backup not exact")
	}
	loaded, _, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || loaded.Projects[0].ID != 21 || !loaded.Settings.CloseToTray {
		t.Fatalf("replacement or local tray preference not persisted: %v", err)
	}
}

func TestA5ExportRejectsUntrustedFieldsAndExistingPath(t *testing.T) {
	clean, err := encodeWorkspaceExport(&State{Projects: []*Project{}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeWorkspaceExport(clean); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(string(clean), `"schemaVersion": 2`, `"schemaVersion": 2, "SchemaVersion": 2`, 1),
		strings.Replace(string(clean), `"settings": {`, `"settings": {"access_token":"synthetic",`, 1),
		strings.Replace(string(clean), `"settings": {`, `"settings": {"eTag":"synthetic",`, 1),
		string(clean) + ` {}`,
	} {
		if _, err := decodeWorkspaceExport([]byte(bad)); err == nil {
			t.Fatal("invalid or secret-bearing transfer accepted")
		}
	}
	path := putWorkspace(t, t.TempDir(), "exists.json", "other content")
	if err := writeWorkspaceExport(path, clean); err == nil {
		t.Fatal("export overwrote existing file")
	}
	if string(workspaceBytes(t, path)) != "other content" {
		t.Fatal("existing export changed")
	}
}
