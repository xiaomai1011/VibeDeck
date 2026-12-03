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

var errFixtureWorkspaceRename = errors.New("fixture workspace rename denied")

func rejectFixtureWorkspaceRename(_, _ string) error {
	return errFixtureWorkspaceRename
}

func workspaceStages(t *testing.T, path string) []string {
	t.Helper()
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var stages []string
	for _, entry := range entries {
		if isWorkspaceStage(path, entry.Name()) {
			stages = append(stages, filepath.Join(dir, entry.Name()))
		}
	}
	return stages
}

func TestAF2ImmediateWorkspaceRecovery(t *testing.T) {
	for _, kind := range []string{"first startup", "migration", "reopen and save"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			path := filepath.Join(dir, "vibedeck.json")
			switch kind {
			case "migration":
				putWorkspace(t, dir, "vibedeck.json", oldWorkspace)
			case "reopen and save":
				prior := openJSONStore(dir, false)
				defer prior.Close()
				if _, err := prior.Load(ctx); err != nil {
					t.Fatal(err)
				}
				if err := prior.Close(); err != nil {
					t.Fatal(err)
				}
			}
			// The pre-AF2 writer could leave this exact path behind on exit.
			const leftover = "interrupted workspace save"
			legacy := putWorkspace(t, dir, "vibedeck.json.tmp", leftover)
			store := openJSONStore(dir, false)
			defer store.Close()
			state, err := store.Load(ctx)
			if err != nil {
				t.Fatalf("immediate open with leftover staging: %v", err)
			}
			if state.Version != dataVersion {
				t.Fatalf("loaded workspace version = %d, want %d", state.Version, dataVersion)
			}
			state.Settings.Username = "fixture-saved"
			if err := store.Save(ctx, state); err != nil {
				t.Fatalf("immediate save with leftover staging: %v", err)
			}
			persisted, version, err := decodeWorkspace(workspaceBytes(t, path))
			if err != nil || version != dataVersion || persisted.Settings.Username != "fixture-saved" {
				t.Fatalf("persisted workspace version = %d, error = %v", version, err)
			}
			if got := string(workspaceBytes(t, legacy)); got != leftover {
				t.Fatalf("legacy staging bytes = %q, want %q", got, leftover)
			}
			if kind == "migration" {
				backups, err := filepath.Glob(path + ".v1.bak-*")
				if err != nil || len(backups) != 1 || string(workspaceBytes(t, backups[0])) != oldWorkspace {
					t.Fatalf("legacy backup not preserved: %v, %v", backups, err)
				}
			}
		})
	}
}

func TestAF2StageCollectionKeepsUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	writer := openJSONStore(dir, false)
	t.Cleanup(func() { _ = writer.Close() })
	old := time.Now().Add(-2 * time.Hour)
	oldFile := func(name string) string {
		path := putWorkspace(t, dir, name, "fixture")
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		return path
	}
	orphan := oldFile(".vibedeck.json.stage-00000000000000000000000000000001.tmp")
	legacy := oldFile("vibedeck.json.tmp")
	unrelated := oldFile("my-document.tmp")
	lookalike := oldFile(".vibedeck.json.stage-0000000000000000000000000000000z.tmp")
	fresh := putWorkspace(t, dir, ".vibedeck.json.stage-00000000000000000000000000000002.tmp", "fixture")
	stageDir := filepath.Join(dir, ".vibedeck.json.stage-00000000000000000000000000000003.tmp")
	if err := os.Mkdir(stageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stageDir, old, old); err != nil {
		t.Fatal(err)
	}

	reader := openJSONStore(dir, false)
	t.Cleanup(func() { _ = reader.Close() })
	if _, err := reader.Load(context.Background()); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("contending open with no workspace: %v", err)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("contending reader removed the orphan: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openJSONStore(dir, false)
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err := reopened.Load(context.Background()); err != nil {
		t.Fatalf("startup with fresh and legacy stages: %v", err)
	}
	if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan still present after write lock acquisition: %v", err)
	}
	for _, path := range []string{legacy, unrelated, lookalike, fresh} {
		if got := string(workspaceBytes(t, path)); got != "fixture" {
			t.Fatalf("collection changed %q to %q", path, got)
		}
	}
	if info, err := os.Stat(stageDir); err != nil || !info.IsDir() {
		t.Fatalf("collection removed a directory: %v", err)
	}
}

func TestAF2StageStatErrorClosesHandleAndAllowsRetry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openJSONStore(dir, false)
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	before := workspaceBytes(t, store.path)
	statErr := errors.New("fixture stage stat failure")
	var staged *os.File
	store.saveOps.statStage = func(f *os.File) (os.FileInfo, error) {
		staged = f
		return nil, statErr
	}
	next := &State{Settings: Settings{Username: "fixture-retry"}}
	if err := store.Save(ctx, next); !errors.Is(err, statErr) {
		t.Fatalf("expected stage Stat failure, got %v", err)
	}
	if staged == nil || !errors.Is(staged.Close(), os.ErrClosed) {
		t.Fatal("failed stage still had an open handle")
	}
	if !bytes.Equal(workspaceBytes(t, store.path), before) || next.Version != 0 {
		t.Fatal("failed write changed the workspace or published its version")
	}
	stages := workspaceStages(t, store.path)
	if len(stages) != 1 || stages[0] != staged.Name() {
		t.Fatalf("expected one owned stage without a verifiable identity, got %v", stages)
	}
	store.saveOps = workspaceSaveOps{}
	if err := store.Save(ctx, next); err != nil {
		t.Fatalf("immediate save after stat failure: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(staged.Name(), old, old); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openJSONStore(dir, false)
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err := reopened.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if stages := workspaceStages(t, reopened.path); len(stages) != 0 {
		t.Fatalf("open under lock did not collect the staged orphan: %v", stages)
	}
}

func TestAF2SavePreservesEditBeforeFinalCheck(t *testing.T) {
	ctx := context.Background()
	store := openJSONStore(t.TempDir(), false)
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	stamp := store.guard.stamp
	external := []byte(`{"version":2,"projects":[],"settings":{"username":"local-edit"}}`)
	next := &State{Settings: Settings{Username: "fixture-save"}}
	var changedAt time.Time
	renameCalled := false
	store.saveOps = workspaceSaveOps{
		beforeCheck: func(tmp string) error {
			if !isWorkspaceStage(store.path, filepath.Base(tmp)) {
				t.Fatalf("unrecognized workspace stage: %s", tmp)
			}
			changedAt = time.Now()
			return os.WriteFile(store.path, external, 0o600)
		},
		rename: func(_, _ string) error {
			renameCalled = true
			return errFixtureWorkspaceRename
		},
	}
	if err := store.Save(ctx, next); !errors.Is(err, ErrReadOnly) || !errors.Is(err, ErrDataChanged) {
		t.Fatalf("save over a local edit returned %v", err)
	}
	if changedAt.IsZero() || renameCalled || next.Version != 0 || !stamp.equals(store.guard.stamp) {
		t.Fatal("the destination check did not abort before rename and publication")
	}
	t.Logf("local edit to save rejection: %s", time.Since(changedAt))
	if got := workspaceBytes(t, store.path); !bytes.Equal(got, external) {
		t.Fatal("save overwrote the newer workspace bytes")
	}
	if stages := workspaceStages(t, store.path); len(stages) != 0 {
		t.Fatalf("rejected save left stages: %v", stages)
	}
	if err := store.Save(ctx, next); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("store did not stay read-only after detecting a local edit: %v", err)
	}
}

func TestAF2FinalDestinationRecheck(t *testing.T) {
	for _, operation := range []string{"deleted", "replaced", "created"} {
		t.Run(operation, func(t *testing.T) {
			ctx := context.Background()
			store := openJSONStore(t.TempDir(), false)
			t.Cleanup(func() { _ = store.Close() })
			path := store.path
			var original []byte
			if operation != "created" {
				if _, err := store.Load(ctx); err != nil {
					t.Fatal(err)
				}
				original = workspaceBytes(t, path)
			}
			var external []byte
			next := &State{Settings: Settings{Username: "fixture-save"}}
			checked := false
			check := func() error {
				if err := store.guard.check(path); err != nil {
					return err
				}
				checked = true
				// Model a local editor's save, deletion, or creation after the
				// slower source read, while the final pathname check still remains.
				switch operation {
				case "deleted":
					return os.Remove(path)
				case "replaced":
					if err := os.Rename(path, path+".previous"); err != nil {
						return err
					}
					external = original
					if err := os.WriteFile(path, external, 0o600); err != nil {
						return err
					}
					mtime := store.guard.stamp.info.ModTime()
					return os.Chtimes(path, mtime, mtime)
				default:
					external = []byte(`{"version":2,"projects":[]}`)
					return os.WriteFile(path, external, 0o600)
				}
			}
			finalCheck := func() error { return store.guard.checkDestination(path) }
			renameCalled := false
			ops := workspaceSaveOps{rename: func(_, _ string) error {
				renameCalled = true
				return errFixtureWorkspaceRename
			}}
			if _, err := saveStateChecked(path, next, check, finalCheck, ops); !errors.Is(err, ErrDataChanged) || !errors.Is(err, ErrReadOnly) {
				t.Fatalf("expected the final destination check to reject %s, got %v", operation, err)
			}
			if !checked || renameCalled || next.Version != 0 {
				t.Fatal("final guard did not abort before rename and publication")
			}
			if operation == "deleted" {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("save recreated a deleted file: %v", err)
				}
			} else if !bytes.Equal(workspaceBytes(t, path), external) {
				t.Fatal("save overwrote the current workspace")
			}
			if stages := workspaceStages(t, path); len(stages) != 0 {
				t.Fatalf("rejected save left stages: %v", stages)
			}
		})
	}
}

func TestAF2RenameHandoffHasSeparateOSResult(t *testing.T) {
	ctx := context.Background()
	store := openJSONStore(t.TempDir(), false)
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	path := store.path
	before := workspaceBytes(t, path)
	check := func() error { return store.guard.check(path) }
	var metadataCheckedAt time.Time
	finalCheck := func() error {
		if err := store.guard.checkDestination(path); err != nil {
			return err
		}
		metadataCheckedAt = time.Now()
		return nil
	}
	calls := 0
	next := &State{Settings: Settings{Username: "fixture-denied"}}
	ops := workspaceSaveOps{rename: func(tmp, dest string) error {
		calls++
		if metadataCheckedAt.IsZero() || dest != path || filepath.Dir(tmp) != filepath.Dir(dest) {
			t.Fatal("rename was not reached after the final destination check")
		}
		t.Logf("final metadata check to replacement handoff: %s", time.Since(metadataCheckedAt))
		// The native rename would receive paths without any expected file ID.
		// Return a separate OS outcome here without changing any file.
		return errFixtureWorkspaceRename
	}}
	if _, err := saveStateChecked(path, next, check, finalCheck, ops); !errors.Is(err, errFixtureWorkspaceRename) {
		t.Fatalf("expected a replacement error after successful checking, got %v", err)
	}
	if calls != 1 || next.Version != 0 || !bytes.Equal(before, workspaceBytes(t, path)) {
		t.Fatal("replacement failure retried itself or published uncommitted state")
	}
	if stages := workspaceStages(t, path); len(stages) != 0 {
		t.Fatalf("failed rename left stages: %v", stages)
	}
}
