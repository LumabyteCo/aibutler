package instance

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ErrAlreadyRunning is returned when another live instance owns the lock.
var ErrAlreadyRunning = errors.New("aibutler is already running")

// Lock is an exclusive per-data-directory single-instance lock. It is an
// O_CREATE|O_EXCL file containing the owner PID; stale locks (dead PID) are
// removed and re-acquired.
type Lock struct {
	path     string
	pid      int
	released bool
}

// AcquireLock creates the lock file or returns ErrAlreadyRunning when a
// live process owns it.
func AcquireLock(dataDir string) (*Lock, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("instance: mkdir: %w", err)
	}
	path := LockPath(dataDir)

	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			pid := os.Getpid()
			_, werr := fmt.Fprintf(f, "%d\n", pid)
			cerr := f.Close()
			if werr != nil || cerr != nil {
				_ = os.Remove(path)
				if werr != nil {
					return nil, fmt.Errorf("instance: write lock: %w", werr)
				}
				return nil, fmt.Errorf("instance: close lock: %w", cerr)
			}
			return &Lock{path: path, pid: pid}, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("instance: create lock: %w", err)
		}

		existingPID := readLockPID(path)
		if existingPID > 0 && processAlive(existingPID) {
			return nil, ErrAlreadyRunning
		}
		// Stale lock: remove and retry once.
		if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
			return nil, fmt.Errorf("instance: remove stale lock: %w", rmErr)
		}
	}
	return nil, ErrAlreadyRunning
}

func readLockPID(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}
	return pid
}

// ProcessAlive reports whether a PID currently exists for this user.
func ProcessAlive(pid int) bool { return processAlive(pid) }

// LockOwner returns the PID recorded in the data dir's lock file, or 0.
func LockOwner(dataDir string) int { return readLockPID(LockPath(dataDir)) }

// Release removes the lock file.
func (l *Lock) Release() error {
	if l == nil || l.released {
		return nil
	}
	l.released = true
	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
