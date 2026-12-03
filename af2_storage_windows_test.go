package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestAF2WindowsInUseDestinationPreserved(t *testing.T) {
	ctx := context.Background()
	store := openJSONStore(t.TempDir(), false)
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	path := store.path
	original := workspaceBytes(t, path)
	stamp := store.guard.stamp
	// An ordinary reader shares reads and writes, but not deletion on Windows.
	inUse, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inUse.Close() })
	next := &State{Settings: Settings{Username: "fixture-after-close"}}
	err = store.Save(ctx, next)
	var linkErr *os.LinkError
	if !errors.As(err, &linkErr) || linkErr.Op != "rename" ||
		(!errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION)) {
		t.Fatalf("expected a native sharing-related replacement error, got %v", err)
	}
	t.Logf("native replacement error for open destination: %v", linkErr.Err)
	if !bytes.Equal(workspaceBytes(t, path), original) || !stamp.equals(store.guard.stamp) || next.Version != 0 {
		t.Fatal("failed native replacement changed committed data")
	}
	if stages := workspaceStages(t, path); len(stages) != 0 {
		t.Fatalf("failed native replacement left stages: %v", stages)
	}
	if err := inUse.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, next); err != nil {
		t.Fatalf("save after closing the reader: %v", err)
	}
	got, version, err := decodeWorkspace(workspaceBytes(t, path))
	if err != nil || version != dataVersion || got.Settings.Username != next.Settings.Username {
		t.Fatalf("save after closing the reader was not persisted: version %d, %v", version, err)
	}
}

func TestAF2WindowsExternalChangeAfterFinalCheck(t *testing.T) {
	for _, operation := range []string{"replace", "remove"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			store := openJSONStore(dir, false)
			t.Cleanup(func() { _ = store.Close() })
			if _, err := store.Load(t.Context()); err != nil {
				t.Fatal(err)
			}
			external, err := encodeWorkspaceV2(&State{Settings: Settings{Username: "external-fixture"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "external-fixture.json"), external, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "af2-test-marker"), []byte("af2 synthetic workspace"), 0o600); err != nil {
				t.Fatal(err)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			var nativeErr error
			externalChanged := false
			store.saveOps.rename = func(tmp, dest string) error {
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				child := exec.CommandContext(ctx, exe, "-test.run=^TestAF2WindowsExternalChangeChild$")
				child.Env = append(os.Environ(), "VIBEDECK_AF2_TEST_OPERATION="+operation, "VIBEDECK_AF2_TEST_DIR="+dir)
				if output, err := child.CombinedOutput(); err != nil {
					t.Fatalf("isolated writer did not finish before native replacement: %v\n%s", err, output)
				}
				assertAF2ExternalOutcome(t, dest, operation, external)
				externalChanged = true
				nativeErr = os.Rename(tmp, dest)
				return nativeErr
			}
			next := &State{Settings: Settings{Username: "app-fixture"}}
			gotErr := store.Save(t.Context(), next)
			if !externalChanged || gotErr != nativeErr {
				t.Fatalf("did not observe the native replacement result: %v", gotErr)
			}
			if gotErr != nil {
				assertAF2ExternalOutcome(t, store.path, operation, external)
				t.Logf("native replacement rejected a target %s after the final check: %v", operation, gotErr)
				return
			}
			got, version, err := decodeWorkspace(workspaceBytes(t, store.path))
			if err != nil || version != dataVersion || got.Settings.Username != "app-fixture" {
				t.Fatalf("native replacement did not leave a complete workspace: version %d, %v", version, err)
			}
			t.Logf("native replacement committed after a separate process performed %s following the final check", operation)
		})
	}
}

func assertAF2ExternalOutcome(t *testing.T, path, operation string, external []byte) {
	t.Helper()
	if operation == "remove" {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("isolated target should be absent: %v", err)
		}
	} else if !bytes.Equal(workspaceBytes(t, path), external) {
		t.Fatal("isolated target does not contain the external write")
	}
}

func TestAF2WindowsExternalChangeChild(t *testing.T) {
	operation := os.Getenv("VIBEDECK_AF2_TEST_OPERATION")
	if operation == "" {
		t.Skip("used only by the isolated native filesystem test")
	}
	dir := os.Getenv("VIBEDECK_AF2_TEST_DIR")
	if !filepath.IsAbs(dir) {
		t.Fatal("a dedicated fixture directory is required")
	}
	marker, err := os.ReadFile(filepath.Join(dir, "af2-test-marker"))
	if err != nil || string(marker) != "af2 synthetic workspace" {
		t.Fatal("a marked synthetic workspace is required")
	}
	path := filepath.Join(dir, "vibedeck.json")
	switch operation {
	case "replace":
		err = os.Rename(filepath.Join(dir, "external-fixture.json"), path)
	case "remove":
		err = os.Remove(path)
	default:
		t.Fatal("unsupported test operation")
	}
	if err != nil {
		t.Fatal(err)
	}
}
