//go:build !(windows || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris || js)

package main

import "errors"

// Unsupported platforms have no native filesystem lock. Do not grant writes
// without a lock or perform any filesystem operations on these platforms.
func newDataLock(string) (DataLock, error) {
	return nil, errors.ErrUnsupported
}
