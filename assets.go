// The repository root owns the embedded assets: Go's //go:embed cannot reach
// outside the directory holding its source file, and all other backend code
// lives under internal/deck. Handing the bytes to the deck package keeps the
// bundled seed and tray icon exactly where the build scripts expect them.
package main

import (
	_ "embed"

	"vibedeck/internal/deck"
)

//go:embed seed/repos.json
var seedJSON []byte

//go:embed resources/icon.png
var trayIconPNG []byte

func init() {
	deck.SetEmbeddedAssets(seedJSON, trayIconPNG)
}
