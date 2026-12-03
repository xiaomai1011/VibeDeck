//go:build windows || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestDataLockAcrossProcesses(t *testing.T) {
	for _, mode := range []string{"exit", "kill"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			cmd, stdin := startDataLockChild(t, dir)
			lock := mustNewDataLock(t, dir)
			ctx := context.Background()
			if err := lock.Acquire(ctx); !errors.Is(err, ErrLocked) || dataLockHeld(lock) {
				t.Fatalf("competing Acquire error = %v, held = %t", err, dataLockHeld(lock))
			}
			if mode == "exit" {
				alias := filepath.Join(t.TempDir(), "workspace-link")
				if err := os.Symlink(dir, alias); err != nil {
					t.Logf("cannot create directory symlink: %v", err)
				} else {
					aliasLock := mustNewDataLock(t, alias)
					if aliasLock.Path() != lock.Path() {
						t.Fatalf("alias lock path %q != canonical %q", aliasLock.Path(), lock.Path())
					}
					if err := aliasLock.Acquire(ctx); !errors.Is(err, ErrLocked) {
						t.Fatalf("alias Acquire error = %v, want ErrLocked", err)
					}
				}
			}
			independent := mustNewDataLock(t, t.TempDir())
			if err := independent.Acquire(ctx); err != nil || !dataLockHeld(independent) {
				t.Fatalf("independent directory Acquire error = %v, held = %t", err, dataLockHeld(independent))
			}

			if mode == "kill" {
				if err := cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				var exitErr *exec.ExitError
				if err := cmd.Wait(); !errors.As(err, &exitErr) {
					t.Fatalf("killed child wait error = %v, want *exec.ExitError", err)
				}
			} else {
				if err := stdin.Close(); err != nil {
					t.Fatal(err)
				}
				if err := cmd.Wait(); err != nil {
					t.Fatalf("child release: %v", err)
				}
			}
			if _, err := os.Stat(lock.Path()); err != nil {
				t.Fatalf("lock file should remain after %s: %v", mode, err)
			}
			if err := lock.Acquire(ctx); err != nil || !dataLockHeld(lock) {
				t.Fatalf("Acquire after %s error = %v, held = %t", mode, err, dataLockHeld(lock))
			}
		})
	}
}

func startDataLockChild(t *testing.T, dir string) (*exec.Cmd, io.WriteCloser) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestDataLockChildProcess$")
	cmd.Env = append(cmd.Environ(), "VIBEDECK_TEST_LOCK_CHILD_DIR="+dir)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "vibedeck-lock-ready\n" {
		t.Fatalf("child did not report lock readiness: %q (%v)", line, err)
	}
	return cmd, stdin
}

func TestDataLockChildProcess(t *testing.T) {
	dir := os.Getenv("VIBEDECK_TEST_LOCK_CHILD_DIR")
	if dir == "" {
		t.Skip("used only by the cross-process lock test")
	}
	lock := mustNewDataLock(t, dir)
	if err := lock.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	fmt.Println("vibedeck-lock-ready")
	// EOF requests a normal release. The parent can also kill this process
	// while it is blocked here, exercising the OS's automatic unlock.
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
}

func TestDataLockCancellationAndRelease(t *testing.T) {
	lock := mustNewDataLock(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := lock.Acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Acquire error = %v", err)
	}
	if _, err := os.Stat(lock.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled Acquire created lock file or unexpected stat error: %v", err)
	}
	for range 2 {
		if err := lock.Acquire(context.Background()); err != nil || !dataLockHeld(lock) {
			t.Fatalf("Acquire error = %v, held = %t", err, dataLockHeld(lock))
		}
	}
	for range 2 {
		if err := lock.Release(); err != nil || dataLockHeld(lock) {
			t.Fatalf("Release error = %v, held = %t", err, dataLockHeld(lock))
		}
	}
	if _, err := os.Stat(lock.Path()); err != nil {
		t.Fatalf("Release removed lock file: %v", err)
	}
}

func TestDataLockDetectsReplacement(t *testing.T) {
	lock := mustNewDataLock(t, t.TempDir())
	if err := lock.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	originalPath := lock.Path() + ".original"
	err := os.Rename(lock.Path(), originalPath)
	if runtime.GOOS == "windows" {
		if err == nil || !dataLockHeld(lock) {
			t.Fatalf("Windows lock did not prevent rename: error = %v, held = %t", err, dataLockHeld(lock))
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock.Path(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if dataLockHeld(lock) {
		t.Fatal("held lock is a different file than the path")
	}
	if err := os.Rename(originalPath, lock.Path()); err != nil {
		t.Fatal(err)
	}
	if dataLockHeld(lock) {
		t.Fatal("invalidated ownership must not be restored")
	}
}

func TestDataLockRejectsNonRegularFile(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		lock := mustNewDataLock(t, t.TempDir())
		if err := os.Mkdir(lock.Path(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := lock.Acquire(context.Background()); err == nil || dataLockHeld(lock) {
			t.Fatalf("directory lock file Acquire error = %v, held = %t", err, dataLockHeld(lock))
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		lock := mustNewDataLock(t, dir)
		target := filepath.Join(dir, "regular-file")
		if err := os.WriteFile(target, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, lock.Path()); err != nil {
			t.Skipf("cannot create file symlink: %v", err)
		}
		if err := lock.Acquire(context.Background()); err == nil || dataLockHeld(lock) {
			t.Fatalf("lock symlink Acquire error = %v, held = %t", err, dataLockHeld(lock))
		}
	})
}

func mustNewDataLock(t *testing.T, dir string) DataLock {
	t.Helper()
	lock, err := newDataLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lock.Release(); err != nil {
			t.Errorf("release lock: %v", err)
		}
	})
	return lock
}
