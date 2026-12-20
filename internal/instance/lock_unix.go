//go:build !windows

package instance

import "syscall"

// processAlive reports whether a PID exists and is signalable by this user.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
