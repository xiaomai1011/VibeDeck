//go:build js && wasm

package main

import (
	"errors"
	"syscall/js"
)

// The renderer never launches a program itself; the signed local desktop host
// performs the fixed, already-validated launch on this machine.
func openLocalTarget(target, path, preferredEditor, preferredTerminal string) error {
	if !isLiveDesktop() || desktopHost.Get("openLocalTarget").Type() != js.TypeFunction {
		return errors.New("当前运行环境不支持打开本地仓库")
	}
	_, err := awaitDesktop("openLocalTarget", target, normalizeLocalPath(path), preferredEditor, preferredTerminal)
	return err
}
