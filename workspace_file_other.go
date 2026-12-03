//go:build !windows

package main

import "os"

func workspacePathInfo(path string) (os.FileInfo, error) {
	return os.Lstat(path)
}
