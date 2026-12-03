//go:build windows && e2e

package deck

import "os"

func init() {
	if os.Getenv("VIBEDECK_E2E_TRAY") == "simulate" {
		// The smoke run still uses the real window, message handler, and menu.
		// Only the Explorer notification call is simulated in a restricted session.
		notifyTrayShell = func(uintptr, *trayNotification) bool { return true }
	}
}
