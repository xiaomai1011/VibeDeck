package deck

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestA4WorkspaceReadersAndWriters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vibedeck.json")
	original := []byte(`{"version":1,"projects":[{"id":11,"name":"synthetic","stage":"building"}],"settings":{"username":"fixture"}}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, ".vibedeck.json.stage-00000000000000000000000000000001.tmp")
	writeOldTemp := func() {
		t.Helper()
		if err := os.WriteFile(tmp, []byte("interrupted"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * time.Hour)
		if err := os.Chtimes(tmp, old, old); err != nil {
			t.Fatal(err)
		}
	}
	writeOldTemp()
	writer, reader, other := &Service{}, &Service{}, &Service{}
	t.Cleanup(func() { _ = writer.closeWorkspace(); _ = reader.closeWorkspace(); _ = other.closeWorkspace() })
	if err := writer.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("writer did not collect old tmp: %v", err)
	}
	migrated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeOldTemp()
	if err := reader.openWorkspaceLocked(filepath.Join(dir, ".")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := reader.GetSnapshot()
	if err != nil || snapshot.ReadOnlyReason == "" || len(snapshot.Projects) != 1 {
		t.Fatalf("read-only snapshot: %+v, %v", snapshot, err)
	}
	if _, err := reader.GetProject(11); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.SaveProjectMeta(ProjectMetaInput{ID: 11, Stage: StageBuilding, Pinned: true}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("pin: %v", err)
	}
	if _, err := reader.SyncNow(context.Background()); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("sync: %v", err)
	}
	if _, err := reader.SaveSettings(SettingsInput{Username: "fixture"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("settings: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, migrated) {
		t.Fatalf("read-only changed file: %v", err)
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Fatalf("reader collected writer's tmp: %v", err)
	}
	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherDir, "vibedeck.json"), original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := other.openWorkspaceLocked(otherDir); err != nil {
		t.Fatal(err)
	}
	if _, err := other.SaveProjectMeta(ProjectMetaInput{ID: 11, Stage: StageBuilding, Pinned: true}); err != nil {
		t.Fatalf("different directory blocked: %v", err)
	}
	if err := writer.closeWorkspace(); err != nil {
		t.Fatal(err)
	}
	if err := reader.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.SaveProjectMeta(ProjectMetaInput{ID: 11, Stage: StageBuilding, Pinned: true}); err != nil {
		t.Fatalf("reopen after lock release: %v", err)
	}
}

func TestA4WorkspaceRefusesSameSizeExternalChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vibedeck.json")
	original := []byte(`{"version":1,"projects":[{"id":11,"name":"first","stage":"building"}]}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	external := bytes.Replace(current, []byte("first"), []byte("other"), 1)
	if bytes.Equal(external, current) {
		t.Fatal("fixture wasn't modified")
	}
	if err := os.WriteFile(path, external, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: 11, Stage: StageBuilding, Pinned: true}); !errors.Is(err, ErrDataChanged) || !errors.Is(err, ErrReadOnly) {
		t.Fatalf("external edit was not blocked: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, external) {
		t.Fatalf("external content overwritten: %v", err)
	}
	if s.state.Projects[0].Pinned {
		t.Fatal("failed write changed the in-memory project")
	}
}

func TestA4LockedMissingWorkspaceNeverSeeds(t *testing.T) {
	dir := t.TempDir()
	lock, err := newDataLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("missing locked workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vibedeck.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected write while locked: %v", err)
	}
}
