//go:build !windows && !js && !headless

package deck

import "github.com/egoist/mygo"

func installCloseToTray(_ *mygo.Window, _ func() bool, _ func()) func() bool {
	return func() bool { return false }
}
