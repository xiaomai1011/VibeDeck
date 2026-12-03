//go:build js && wasm

// VibeDeck's WASM desktop host. All backend code lives in
// vibedeck/internal/deck; this file is only the entrypoint that hands control
// to the deck package's RPC dispatcher.
package main

import "vibedeck/internal/deck"

func main() {
	deck.RunElectronWASM()
}
