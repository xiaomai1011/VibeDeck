//go:build !windows

package deck

import "os"

func workspacePathInfo(path string) (os.FileInfo, error) {
	return os.Lstat(path)
}
