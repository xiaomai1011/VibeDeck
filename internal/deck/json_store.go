package deck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// State is the in-memory model; JSONStore owns the versioned wire representation.
type State = appState

type Store interface {
	Load(context.Context) (*State, error)
	Save(context.Context, *State) error
	Close() error
}

const lastGoodSuffix = ".last-good"

type JSONStore struct {
	path    string
	guard   *workspaceGuard
	saveOps workspaceSaveOps // zero in production
}

var _ Store = (*JSONStore)(nil)

func openJSONStore(dir string, preview bool) *JSONStore {
	root, guard := openWorkspaceGuard(dir, preview)
	path := filepath.Join(root, "vibedeck.json")
	guard.cleanOrphanStages(path, time.Now())
	return &JSONStore{path: path, guard: guard}
}

func (s *JSONStore) Load(ctx context.Context) (*State, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, stamp, err := readWorkspaceFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("无法读取工作区：%w", err)
	}
	s.guard.stamp = stamp
	if stamp.info == nil {
		if err := s.guard.check(s.path); err != nil {
			return nil, err
		}
		seed, err := stateFromSeed()
		if err != nil {
			return nil, err
		}
		if err := s.Save(ctx, seed); err != nil {
			return nil, err
		}
		return seed, nil
	}
	loaded, version, err := decodeWorkspace(data)
	if err != nil {
		if errors.Is(err, errNewerWorkspace) || s.guard.readOnly != nil {
			return nil, fmt.Errorf("无法打开工作区；原文件未修改：%w", err)
		}
		backup, backupErr := s.backup(ctx, data, ".corrupt-")
		if backupErr != nil {
			return nil, fmt.Errorf("工作区无法读取；原文件未修改，未能创建损坏备份：%w", backupErr)
		}
		return nil, fmt.Errorf("工作区无法读取；原文件未修改，备份位于 %s：%w", backup, err)
	}
	classificationChanged := classifyLocalExamples(loaded)
	if s.guard.readOnly != nil {
		return loaded, nil
	}
	if version < dataVersion || classificationChanged {
		kind := ".examples.bak-"
		if version < dataVersion {
			kind = ".v1.bak-"
		}
		backup, err := s.backup(ctx, data, kind)
		if err != nil {
			return nil, fmt.Errorf("未能备份旧工作区，迁移已取消：%w", err)
		}
		if err := s.Save(ctx, loaded); err != nil {
			return nil, fmt.Errorf("迁移未完成；原文件未修改，备份位于 %s：%w", backup, err)
		}
	}
	return loaded, nil
}

func (s *JSONStore) Save(ctx context.Context, next *State) error {
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.guard.check(s.path)
	}
	if err := check(); err != nil {
		return err
	}
	finalCheck := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.guard.checkDestination(s.path)
	}
	ops := s.saveOps
	if ops.backup == nil {
		ops.backup = func() error { return s.writeLastGood(ctx) }
	}
	stamp, err := saveStateChecked(s.path, next, check, finalCheck, ops)
	if err != nil {
		return err
	}
	s.guard.stamp = stamp
	return nil
}

// RestoreLastGood replaces the primary with the last complete save after
// preserving the current bytes. Callers must obtain the workspace write lock
// through the normal store lifecycle before invoking it.
func (s *JSONStore) RestoreLastGood(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, stamp, err := readWorkspaceFile(s.path)
	if err != nil {
		return err
	}
	// Load records the primary stamp before returning a decode error. Restore
	// can also be invoked directly by tests or an operator path, so establish
	// the same baseline here.
	s.guard.stamp = stamp
	if err := s.guard.checkLock(); err != nil {
		return err
	}
	backupData, backupStamp, err := readWorkspaceFile(s.path + lastGoodSuffix)
	if err != nil {
		return err
	}
	if backupStamp.info == nil {
		return errors.New("没有可用的最后良好备份")
	}
	restored, _, err := decodeWorkspace(backupData)
	if err != nil {
		return fmt.Errorf("最后良好备份无法读取：%w", err)
	}
	if stamp.info != nil {
		if _, err := s.backup(ctx, data, ".restore-before-"); err != nil {
			return fmt.Errorf("恢复前无法保留当前数据：%w", err)
		}
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.guard.check(s.path)
	}
	finalCheck := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.guard.checkDestination(s.path)
	}
	restoredStamp, err := saveStateChecked(s.path, restored, check, finalCheck, workspaceSaveOps{rename: s.saveOps.rename, writeStage: s.saveOps.writeStage})
	if err != nil {
		return err
	}
	s.guard.stamp = restoredStamp
	return nil
}

// writeLastGood snapshots the current valid primary immediately before a
// replacement. A failed snapshot aborts the save before the primary changes.
func (s *JSONStore) writeLastGood(ctx context.Context) error {
	current, currentStamp, err := readWorkspaceFile(s.path)
	if err != nil {
		return err
	}
	if currentStamp.info == nil {
		return nil
	}
	if _, _, err := decodeWorkspace(current); err != nil {
		return fmt.Errorf("当前工作区不是有效备份，已取消保存：%w", err)
	}
	target := s.path + lastGoodSuffix
	if prior, priorStamp, err := readWorkspaceFile(target); err == nil && priorStamp.info != nil && bytes.Equal(prior, current) {
		return nil
	}
	return s.replaceExactBackup(ctx, current, target)
}

func (s *JSONStore) replaceExactBackup(ctx context.Context, data []byte, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+"-*")
	if err != nil {
		return err
	}
	name := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if err := writeSynced(f, data); err != nil {
		return err
	}
	copy, _, err := readWorkspaceFile(name)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, copy) {
		return errors.New("最后良好备份读回校验失败")
	}
	_ = syncStoreDirectory(filepath.Dir(name))
	if err := os.Rename(name, target); err != nil {
		return err
	}
	ok = true
	_ = syncStoreDirectory(filepath.Dir(target))
	return nil
}

func (s *JSONStore) Close() error {
	if s.guard.lock != nil {
		return s.guard.lock.Release()
	}
	return nil
}

// backup preserves exact original bytes and never overwrites a previous backup.
func (s *JSONStore) backup(ctx context.Context, data []byte, kind string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := s.guard.check(s.path); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+kind+time.Now().UTC().Format("20060102T150405Z")+"-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	err = writeSynced(f, data)
	if err != nil {
		return "", err
	}
	copy, _, err := readWorkspaceFile(name)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(data, copy) {
		return "", errors.New("备份读回校验失败")
	}
	_ = syncStoreDirectory(filepath.Dir(name))
	ok = true
	return name, nil
}

func writeSynced(f *os.File, data []byte) error {
	n, err := f.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func syncStoreDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close()) // unsupported on some platforms, including Windows
}
