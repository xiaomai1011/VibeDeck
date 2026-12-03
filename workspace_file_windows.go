package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func workspacePathInfo(path string) (os.FileInfo, error) {
	// Get metadata and file ID from the same no-follow handle. On Windows,
	// os.Lstat can defer fetching the file ID until os.SameFile is called.
	f, err := os.OpenFile(path, os.O_RDONLY|windows.O_FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	return info, errors.Join(err, f.Close())
}
