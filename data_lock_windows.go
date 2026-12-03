package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func openDataLockFile(path string) (*os.File, error) {
	// os.OpenFile uses a non-inheritable handle and does not share deletion
	// access, preventing an ordinary rename or removal while the lock is held.
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR|windows.O_FILE_FLAG_OPEN_REPARSE_POINT, 0o600)
}

func dataLockPathInfo(path string) (os.FileInfo, error) {
	// Take the file ID from a handle that did not follow the final path
	// component. os.Lstat may defer the file-ID lookup until os.SameFile.
	file, err := os.OpenFile(path, os.O_RDONLY|windows.O_FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}

func tryDataLockFile(file *os.File) error {
	var offset windows.Overlapped
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &offset)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrLocked
	}
	return err
}

func unlockDataLockFile(file *os.File) error {
	var offset windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &offset)
}
