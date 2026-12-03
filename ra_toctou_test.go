package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRALastGoodBackupSurvivesFailedSave(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openJSONStore(dir, false)
	defer store.Close()
	state, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Username = "second"
	state.User.Login = "second"
	if err := store.Save(ctx, state); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(store.path + lastGoodSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(backup, first) {
		t.Fatal("last-good backup does not contain the previous complete save")
	}
	store.saveOps.backup = func() error { return errors.New("injected backup write failure") }
	state.Settings.Username = "third"
	if err := store.Save(ctx, state); err == nil {
		t.Fatal("save succeeded after backup failure")
	}
	after, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, second) {
		t.Fatal("failed save changed the primary")
	}
	backup, err = os.ReadFile(store.path + lastGoodSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(backup, first) {
		t.Fatal("failed save damaged the last-good backup")
	}
	if stages := workspaceStages(t, store.path); len(stages) != 0 {
		t.Fatalf("staging files left behind: %v", stages)
	}
}

func TestRAStageWriteFailureAndFinalReplaceFailureKeepOriginal(t *testing.T) {
	ctx := context.Background()
	for _, scenario := range []struct {
		name string
		set  func(*JSONStore)
	}{
		{"stage write", func(s *JSONStore) {
			s.saveOps.writeStage = func(*os.File, []byte) error { return errors.New("injected stage write failure") }
		}},
		{"final replace", func(s *JSONStore) {
			s.saveOps.rename = func(string, string) error { return errors.New("injected final replace failure") }
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			store := openJSONStore(t.TempDir(), false)
			defer store.Close()
			state, err := store.Load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(store.path)
			if err != nil {
				t.Fatal(err)
			}
			scenario.set(store)
			state.Settings.Username = "changed"
			if err := store.Save(ctx, state); err == nil {
				t.Fatal("save unexpectedly succeeded")
			}
			after, err := os.ReadFile(store.path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(after, original) {
				t.Fatal("failed save changed the primary")
			}
			if stages := workspaceStages(t, store.path); len(stages) != 0 {
				t.Fatalf("staging files left behind: %v", stages)
			}
		})
	}
}

func TestRARestoreLastGoodAfterCorruptPrimary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openJSONStore(dir, false)
	defer store.Close()
	state, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Username = "first"
	state.User.Login = "first"
	if err := store.Save(ctx, state); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Username = "second"
	state.User.Login = "second"
	if err := store.Save(ctx, state); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{broken")
	if err := os.WriteFile(store.path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx); err == nil {
		t.Fatal("corrupt primary unexpectedly loaded")
	}
	if err := store.RestoreLastGood(ctx); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, first) {
		t.Fatal("restored primary is not the last complete save")
	}
	preserved, err := filepath.Glob(store.path + ".restore-before-*")
	if err != nil || len(preserved) != 1 {
		t.Fatalf("restore-before backups = %v, err=%v", preserved, err)
	}
	if data, err := os.ReadFile(preserved[0]); err != nil || !bytes.Equal(data, corrupt) {
		t.Fatalf("corrupt primary was not preserved exactly: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openJSONStore(dir, false)
	defer reopened.Close()
	loaded, err := reopened.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Settings.Username != "first" {
		t.Fatalf("restored username = %q, want first", loaded.Settings.Username)
	}
}

func TestRAServiceRestoreLastGoodAfterInitFailure(t *testing.T) {
	s := &Service{}
	dir := t.TempDir()
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	defer s.closeWorkspace()
	s.state.Settings.Username = "first"
	s.state.User.Login = "first"
	if err := s.commitStateLocked(s.state); err != nil {
		t.Fatal(err)
	}
	s.state.Settings.Username = "second"
	s.state.User.Login = "second"
	if err := s.commitStateLocked(s.state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.openWorkspaceLocked(dir); err == nil {
		t.Fatal("corrupt workspace unexpectedly initialized")
	}
	if err := s.RestoreLastGood(); err != nil {
		t.Fatal(err)
	}
	if s.state.Settings.Username != "first" {
		t.Fatalf("restored username = %q, want first", s.state.Settings.Username)
	}
}

func TestRARestoreFailurePreservesCorruptPrimaryAndLastGood(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openJSONStore(dir, false)
	defer store.Close()
	state, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Username = "second"
	if err := store.Save(ctx, state); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{broken")
	if err := os.WriteFile(store.path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx); err == nil {
		t.Fatal("corrupt primary unexpectedly loaded")
	}
	store.saveOps.rename = func(string, string) error { return errors.New("injected restore replace failure") }
	if err := store.RestoreLastGood(ctx); err == nil {
		t.Fatal("restore unexpectedly succeeded")
	}
	current, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(current, corrupt) {
		t.Fatal("failed restore changed the corrupt primary")
	}
	backup, err := os.ReadFile(store.path + lastGoodSuffix)
	if err != nil || !bytes.Equal(backup, first) {
		t.Fatalf("failed restore damaged the last-good backup: %v", err)
	}
}

func TestRACrashDuringSaveChild(t *testing.T) {
	if os.Getenv("RA_CRASH_CHILD") == "" {
		t.Skip("child helper")
	}
	store := openJSONStore(os.Getenv("RA_CRASH_DIR"), false)
	defer store.Close()
	state, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Username = "crashed"
	store.saveOps.rename = func(string, string) error {
		os.Exit(23)
		return nil
	}
	_ = store.Save(context.Background(), state)
}

func TestRACrashDuringSaveLeavesReadablePrimary(t *testing.T) {
	dir := t.TempDir()
	store := openJSONStore(dir, false)
	state, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Username = "first"
	state.User.Login = "first"
	if err := store.Save(context.Background(), state); err != nil {
		t.Fatal(err)
	}
	primary, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestRACrashDuringSaveChild$")
	cmd.Env = append(os.Environ(), "RA_CRASH_CHILD=1", "RA_CRASH_DIR="+dir)
	err = cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
		t.Fatalf("child exit = %v, want code 23", err)
	}

	reopened := openJSONStore(dir, false)
	defer reopened.Close()
	loaded, err := reopened.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Settings.Username != "first" {
		t.Fatalf("after crash username = %q, want first", loaded.Settings.Username)
	}
	after, err := os.ReadFile(reopened.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, primary) {
		t.Fatal("a process exit during replace changed the readable primary")
	}
}

func TestRAServiceRestoreLastGoodReResolvesTokenAndRetriesAfterLock(t *testing.T) {
	dir := t.TempDir()
	slot := credentialSlotPrefix + "0123456789abcdef0123456789abcdef"
	s := &Service{
		tokenDeps: &tokenPolicyDeps{
			LoadSlot: func(key string) ([]byte, error) {
				if key == slot {
					return []byte("github_pat_restored_9999"), nil
				}
				return nil, errors.New("missing")
			},
		},
	}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	defer s.closeWorkspace()
	s.state.Settings.Username = "first"
	s.state.User.Login = "first"
	s.state.CredentialSelection = slot
	if err := s.commitStateLocked(s.state); err != nil {
		t.Fatal(err)
	}
	s.state.Settings.Username = "second"
	s.state.User.Login = "second"
	if err := s.commitStateLocked(s.state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.openWorkspaceLocked(dir); err == nil {
		t.Fatal("corrupt workspace unexpectedly initialized")
	}
	lock, err := newDataLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreLastGood(); !errors.Is(err, ErrReadOnly) {
		lock.Release()
		t.Fatalf("RestoreLastGood while locked = %v, want ErrReadOnly", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreLastGood(); err != nil {
		t.Fatalf("RestoreLastGood retry after lock release failed: %v", err)
	}
	snap, err := s.GetSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Settings.TokenSaved || snap.Settings.TokenHint != "••••••••9999" {
		t.Fatalf("restored token settings = %+v, want saved keychain token hint ••••••••9999", snap.Settings)
	}
}

func TestRAServiceGetSnapshotRetriesAfterWorkspaceRepairedWithoutDuplicateCorruptBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vibedeck.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{initialized: true}
	defer s.closeWorkspace()
	s.initErr = s.openWorkspaceLocked(dir)
	if s.initErr == nil {
		t.Fatal("corrupt workspace unexpectedly opened")
	}
	if _, err := s.GetSnapshot(); err == nil {
		t.Fatal("GetSnapshot succeeded while primary remained corrupt")
	}
	backups, err := filepath.Glob(path + ".corrupt-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("corrupt backups after unchanged retry = %v, want exactly 1", backups)
	}
	if err := os.WriteFile(path, []byte(`{"version":2,"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err := s.GetSnapshot()
	if err != nil {
		t.Fatalf("GetSnapshot did not recover after primary was repaired: %v", err)
	}
	if len(snap.Projects) != 0 || snap.ReadOnlyReason != "" {
		t.Fatalf("recovered snapshot = %+v, want writable empty workspace", snap)
	}
}
