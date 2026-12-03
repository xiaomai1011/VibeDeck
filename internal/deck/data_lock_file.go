//go:build windows || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package deck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const dataLockFilename = ".vibedeck.lock"

var errDataLockFileChanged = errors.New("data lock file is no longer in place")

type fileDataLock struct {
	path string
	mu   sync.Mutex
	file *os.File
	info os.FileInfo
}

var _ heldDataLock = (*fileDataLock)(nil)

// newDataLock resolves an existing data directory without opening or creating
// the lock file. Callers should also use this canonical directory for data I/O.
func newDataLock(dir string) (DataLock, error) {
	if dir == "" {
		return nil, errors.New("data directory must not be empty")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	dir, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("check data directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("data directory %q is not a directory", dir)
	}
	return &fileDataLock{path: filepath.Join(dir, dataLockFilename)}, nil
}

func (l *fileDataLock) Path() string { return l.path }

func (l *fileDataLock) Acquire(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if l.file != nil {
		if l.held() {
			return nil
		}
		return fmt.Errorf("%s: %w", l.path, errDataLockFileChanged)
	}

	file, err := openDataLockFile(l.path)
	if err != nil {
		return fmt.Errorf("open data lock: %w", err)
	}
	defer func() {
		if l.file != file {
			_ = file.Close()
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat data lock: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("data lock %q is not a regular file", l.path)
	}
	if err := tryDataLockFile(file); err != nil {
		return fmt.Errorf("lock %q: %w", l.path, err)
	}
	if !dataLockFileMatches(l.path, info) {
		return fmt.Errorf("%s: %w", l.path, errDataLockFileChanged)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	l.file, l.info = file, info
	return nil
}

func dataLockFileMatches(path string, info os.FileInfo) bool {
	current, err := dataLockPathInfo(path)
	return err == nil && current.Mode().IsRegular() && os.SameFile(info, current)
}

func (l *fileDataLock) Held() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held()
}

func (l *fileDataLock) held() bool {
	// After detecting deletion/replacement, do not resume writes even if
	// the original file is restored. Keep the native handle until Release.
	if l.file == nil || l.info == nil {
		return false
	}
	if !dataLockFileMatches(l.path, l.info) {
		l.info = nil
		return false
	}
	return true
}

func (l *fileDataLock) Release() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	file := l.file
	l.file, l.info = nil, nil
	return errors.Join(unlockDataLockFile(file), file.Close())
}
