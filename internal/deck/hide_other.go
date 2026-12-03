//go:build !windows

package deck

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
