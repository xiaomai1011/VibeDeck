package deck

import (
	"os"
	"path/filepath"
)

// The root package embeds the repository assets in its init, but the deck test
// binary never compiles it. Read the same files from the repository root so
// tests see byte-identical seed and icon data.
func init() {
	if embeddedSeedJSON != nil && embeddedTrayIcon != nil {
		return
	}
	root := filepath.Join("..", "..")
	var seed, icon []byte
	if embeddedSeedJSON == nil {
		seed, _ = os.ReadFile(filepath.Join(root, "seed", "repos.json"))
	}
	if embeddedTrayIcon == nil {
		icon, _ = os.ReadFile(filepath.Join(root, "resources", "icon.png"))
	}
	SetEmbeddedAssets(seed, icon)
}
