package deck

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrReadOnly    = errors.New("工作区当前为只读")
	ErrDataChanged = errors.New("数据文件已被外部修改，请关闭后重新打开工作区")
)

type workspaceStamp struct {
	info os.FileInfo // nil only when the file did not exist
	hash [sha256.Size]byte
}

func sameMetadata(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func readWorkspaceFile(path string) ([]byte, workspaceStamp, error) {
	return readWorkspaceFileBounded(path, maxWorkspaceBytes)
}

func readWorkspaceFileBounded(path string, limit int64) ([]byte, workspaceStamp, error) {
	link, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, workspaceStamp{}, nil
	}
	if err != nil {
		return nil, workspaceStamp{}, err
	}
	if !link.Mode().IsRegular() {
		return nil, workspaceStamp{}, fmt.Errorf("工作区数据必须是普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, workspaceStamp{}, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return nil, workspaceStamp{}, err
	}
	if !sameMetadata(link, before) {
		return nil, workspaceStamp{}, ErrDataChanged
	}
	if before.Size() < 0 || before.Size() > limit {
		return nil, workspaceStamp{}, fmt.Errorf("数据文件超过 %d MiB 限制", limit>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, workspaceStamp{}, err
	}
	after, err := workspacePathInfo(path)
	if err != nil || int64(len(data)) != before.Size() || !sameMetadata(before, after) {
		return nil, workspaceStamp{}, ErrDataChanged
	}
	return data, workspaceStamp{info: before, hash: sha256.Sum256(data)}, nil
}

func (a workspaceStamp) equals(b workspaceStamp) bool {
	if a.info == nil || b.info == nil {
		return a.info == nil && b.info == nil
	}
	return sameMetadata(a.info, b.info) && a.hash == b.hash
}

type workspaceGuard struct {
	lock     DataLock
	stamp    workspaceStamp
	preview  bool
	readOnly error
}

func openWorkspaceGuard(dir string, preview bool) (string, *workspaceGuard) {
	guard := &workspaceGuard{preview: preview}
	if preview {
		return dir, guard
	} // offline synthetic Electron profile; never a real workspace
	lock, err := newDataLock(dir)
	if err == nil {
		dir = filepath.Dir(lock.Path())
		err = lock.Acquire(context.Background())
	}
	if err != nil {
		message := "无法锁定数据目录；你可以浏览和导出，不能保存或同步。"
		if errors.Is(err, ErrLocked) {
			message = "另一个实例正在使用此工作区；你可以浏览和导出，不能保存或同步。"
		}
		guard.readOnly = fmt.Errorf("%w：%s", ErrReadOnly, message)
	} else {
		guard.lock = lock
	}
	return dir, guard
}

func (g *workspaceGuard) checkLock() error {
	if g.readOnly != nil {
		return g.readOnly
	}
	if !g.preview && !dataLockHeld(g.lock) {
		g.readOnly = fmt.Errorf("%w：数据锁已失效，请重新打开工作区。", ErrReadOnly)
	}
	return g.readOnly
}

func (g *workspaceGuard) changed() error {
	g.readOnly = fmt.Errorf("%w：%w", ErrReadOnly, ErrDataChanged)
	return g.readOnly
}

func (g *workspaceGuard) check(path string) error {
	if g == nil {
		return nil
	} // service test fixtures supply their own private file
	if err := g.checkLock(); err != nil {
		return err
	}
	_, current, err := readWorkspaceFile(path)
	if err != nil || !g.stamp.equals(current) {
		return g.changed()
	}
	return nil
}

// The preceding full reads verify contents. The last metadata snapshot catches
// path changes that happen while the stage and destination are being checked.
func (g *workspaceGuard) checkDestination(path string) error {
	if err := g.checkLock(); err != nil {
		return err
	}
	current, err := workspacePathInfo(path)
	if g.stamp.info == nil && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !sameMetadata(g.stamp.info, current) {
		return g.changed()
	}
	return nil
}

// Only the OS lock holder may collect old files in the reserved stage namespace.
// The ambiguous legacy .tmp name is left alone and does not block any save.
func (g *workspaceGuard) cleanOrphanStages(path string, now time.Time) {
	if g == nil || !dataLockHeld(g.lock) {
		return
	}
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isWorkspaceStage(path, entry.Name()) {
			continue
		}
		if !dataLockHeld(g.lock) {
			return
		}
		tmp := filepath.Join(dir, entry.Name())
		if info, err := workspacePathInfo(tmp); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > time.Hour {
			_ = os.Remove(tmp)
		}
	}
}
