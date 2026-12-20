//go:build windows

package instance

import "os"

// processAlive is conservative on Windows (Go's os.FindProcess does not
// verify existence): a positive PID is assumed alive so a stale lock is never
// removed while another instance might own it.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	_, err := os.FindProcess(pid)
	return err == nil
}
