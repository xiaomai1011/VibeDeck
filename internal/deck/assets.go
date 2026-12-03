package deck

// The bundled assets live at the repository root (seed/repos.json and
// resources/icon.png). A //go:embed directive cannot reach outside its own
// directory tree, so the thin root entrypoint embeds them and hands them to
// this package from init with SetEmbeddedAssets.
var (
	// embeddedSeedJSON is the reviewed first-launch seed.
	embeddedSeedJSON []byte
	// embeddedTrayIcon is the notification-area icon.
	embeddedTrayIcon []byte
	// seedJSON is the seed the store loads. Tests and the WASM entrypoint may
	// replace it before the workspace is opened.
	seedJSON []byte
)

// SetEmbeddedAssets installs the repository assets embedded by the root
// package. A nil value leaves the current asset untouched.
func SetEmbeddedAssets(liveSeed, trayIcon []byte) {
	if liveSeed != nil {
		embeddedSeedJSON = liveSeed
		if seedJSON == nil {
			seedJSON = liveSeed
		}
	}
	if trayIcon != nil {
		embeddedTrayIcon = trayIcon
	}
}
