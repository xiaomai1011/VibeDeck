package main

import (
	"bytes"
	"errors"
	"testing"
)

func TestCloseToTrayPublishesOnlySavedPreference(t *testing.T) {
	if !closeToTraySupported {
		t.Skip("Windows tray preference")
	}
	dir := t.TempDir()
	path := putWorkspace(t, dir, "vibedeck.json", `{"version":1,"projects":[]}`)
	s := &Service{}
	if err := s.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeWorkspace() })
	assertPreference := func(want bool) {
		t.Helper()
		loaded, _, err := decodeWorkspace(workspaceBytes(t, path))
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Settings.CloseToTray != want || s.closeToTrayEnabled.Load() != want || s.settingsViewLocked().CloseToTray != want {
			t.Fatalf("disk, window and settings must all have close-to-tray %t", want)
		}
	}
	assertPreference(false)
	before := workspaceBytes(t, path)
	s.store.saveOps.rename = rejectFixtureWorkspaceRename
	if err := s.SetCloseToTray(true); !errors.Is(err, errFixtureWorkspaceRename) {
		t.Fatalf("expected replacement error, got %v", err)
	}
	assertPreference(false)
	if !bytes.Equal(workspaceBytes(t, path), before) {
		t.Fatal("failed save rewrote the workspace")
	}
	s.store.saveOps.rename = nil
	if err := s.SetCloseToTray(true); err != nil {
		t.Fatal(err)
	}
	assertPreference(true)

	reader := &Service{}
	if err := reader.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.closeWorkspace() })
	if !reader.settingsViewLocked().CloseToTray || !errors.Is(reader.SetCloseToTray(false), ErrReadOnly) {
		t.Fatal("read-only opening did not retain and protect the saved preference")
	}
	assertPreference(true)
	if err := s.SetCloseToTray(false); err != nil {
		t.Fatal(err)
	}
	assertPreference(false)
}
