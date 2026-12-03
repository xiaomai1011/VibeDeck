package deck

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func workspaceInstanceIdentity(dir string) string {
	f, err := os.Open(dir)
	if err != nil {
		return dir
	}
	defer f.Close()
	handle := windows.Handle(f.Fd())
	// FileIdInfo preserves the full 128-bit identity on filesystems such as ReFS.
	var id struct {
		Volume uint64
		File   [16]byte
	}
	if err := windows.GetFileInformationByHandleEx(handle, windows.FileIdInfo, (*byte)(unsafe.Pointer(&id)), uint32(unsafe.Sizeof(id))); err == nil && id.File != [16]byte{} {
		return fmt.Sprintf("file-id:%x:%x", id.Volume, id.File)
	}
	var legacy windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &legacy); err == nil && (legacy.FileIndexHigh != 0 || legacy.FileIndexLow != 0) {
		return fmt.Sprintf("file-index:%x:%08x%08x", legacy.VolumeSerialNumber, legacy.FileIndexHigh, legacy.FileIndexLow)
	}
	// Unsupported file identity queries affect activation only. Store writes
	// still require ownership of the native lock file in this directory.
	return dir
}
