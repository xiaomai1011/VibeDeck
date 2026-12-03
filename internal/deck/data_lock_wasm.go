//go:build js && wasm

package deck

import (
	"context"
	"errors"
	"syscall/js"
)

// desktopHostLock delegates the exclusive workspace lock to the signed local
// desktop host, which owns the only reliable native file lock on this machine.
// The offline Electron preview never reaches this type.
type desktopHostLock struct {
	dir  string
	held bool
}

var _ heldDataLock = (*desktopHostLock)(nil)

func newDataLock(dir string) (DataLock, error) {
	if !isLiveDesktop() || desktopHost.Get("acquireLock").Type() != js.TypeFunction {
		return nil, errors.ErrUnsupported
	}
	if dir == "" {
		return nil, errors.New("data directory must not be empty")
	}
	return &desktopHostLock{dir: normalizeLocalPath(dir)}, nil
}

func (l *desktopHostLock) Path() string {
	return l.dir + "/.vibedeck.lock"
}

func (l *desktopHostLock) Held() bool {
	return l.held
}

func (l *desktopHostLock) Acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	v, err := awaitDesktop("acquireLock", l.dir)
	if err != nil {
		return err
	}
	if v.Type() != js.TypeBoolean {
		return errors.New("invalid desktop lock reply")
	}
	if !v.Bool() {
		return ErrLocked
	}
	l.held = true
	return nil
}

func (l *desktopHostLock) Release() error {
	if !l.held {
		return nil
	}
	l.held = false
	_, err := awaitDesktop("releaseLock", l.dir)
	return err
}
