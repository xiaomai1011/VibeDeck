//go:build !js && !headless

// VibeDeck is a local desk for GitHub projects: what each one is, how alive
// it is, and what to do next. Built with Go and MyGo; the interface is a
// TypeScript page in the system web view. All backend code lives in
// vibedeck/internal/deck; this file is only the native entrypoint.
package main

import "vibedeck/internal/deck"

func main() {
	// deck.Run owns the workspace singleton and binds *deck.Service, so every
	// RPC method keeps its Service.* name on the wire.
	deck.Run()
}
