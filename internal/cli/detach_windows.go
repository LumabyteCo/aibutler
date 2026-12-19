//go:build windows

package cli

import "os/exec"

// detachCommand is a no-op on Windows.
func detachCommand(_ *exec.Cmd) {}
