package deck

import (
	"context"
	"errors"
)

// ErrLocked reports that another handle already holds the data directory lock.
var ErrLocked = errors.New("VibeDeck data directory is locked")

// DataLock is an exclusive operating-system lock for one data directory.
// Acquire tries once rather than waiting for a competing process to exit.
// Release frees the native lock without removing the lock file.
type DataLock interface {
	Acquire(ctx context.Context) error
	Release() error
	Path() string
}

type heldDataLock interface {
	DataLock
	Held() bool
}

func dataLockHeld(lock DataLock) bool {
	held, ok := lock.(heldDataLock)
	return ok && held.Held()
}
