//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// detachCommand puts the child in a new session so it survives the parent
// terminal closing.
func detachCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
