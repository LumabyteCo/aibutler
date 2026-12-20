// Package instance manages the per-user runtime state for `aibutler up`:
// the single-instance lock, instance.json state file, bind-first port
// allocation, and instance-identity health checks.
package instance

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// StateFile is the running-instance metadata file inside the data dir.
	StateFile = "instance.json"
	// LockFile is the single-instance lock inside the data dir.
	LockFile = "instance.lock"
	// LogFile receives detached child stdout/stderr for `aibutler up`.
	LogFile = "aibutler.log"

	// InstanceHeader identifies responses from a particular instance.
	InstanceHeader = "X-Aibutler-Instance"
)

// State describes one running AI Butler instance. It is written 0600 in the
// 0700 data directory after the WebChat listener is bound.
type State struct {
	Version       string    `json:"version"`
	InstanceID    string    `json:"instance_id"`
	PID           int       `json:"pid"`
	Bind          string    `json:"bind"`
	Port          int       `json:"port"`
	URL           string    `json:"url"`
	HandoffToken  string    `json:"handoff_token,omitempty"`
	StartedAt     time.Time `json:"started_at"`
	OllamaURL     string    `json:"ollama_url,omitempty"`
	OllamaPID     int       `json:"ollama_pid,omitempty"`
	OllamaManaged bool      `json:"ollama_managed,omitempty"`
	// Docker is true when this instance is managed through the optional
	// Docker Compose bundle (`aibutler up --docker`). PID is 0 in that case;
	// stop uses ComposeFile/ComposeProject instead of signaling a PID.
	Docker         bool   `json:"docker,omitempty"`
	ComposeFile    string `json:"compose_file,omitempty"`
	ComposeProject string `json:"compose_project,omitempty"`
}

// StatePath returns the instance state path for a data directory.
func StatePath(dataDir string) string { return filepath.Join(dataDir, StateFile) }

// LockPath returns the instance lock path for a data directory.
func LockPath(dataDir string) string { return filepath.Join(dataDir, LockFile) }

// LogPath returns the detached-run log path for a data directory.
func LogPath(dataDir string) string { return filepath.Join(dataDir, LogFile) }

// NewToken returns a cryptographically random 256-bit hex token.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("instance: generate token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// BaseURL builds the loopback-friendly base URL for a bind address and port.
func BaseURL(bind string, port int) string {
	host := localHostForURL(bind)
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

// HandoffURL returns the browser handoff URL for a state.
func HandoffURL(st *State) string {
	if st == nil || st.URL == "" {
		return ""
	}
	if st.HandoffToken == "" {
		return strings.TrimRight(st.URL, "/") + "/"
	}
	return strings.TrimRight(st.URL, "/") + "/auth/handoff?code=" + st.HandoffToken
}

func localHostForURL(bind string) string {
	b := strings.TrimSpace(bind)
	switch b {
	case "", "localhost", "127.0.0.1", "0.0.0.0", "::", "[::]":
		return "127.0.0.1"
	case "::1", "[::1]":
		return "::1"
	default:
		return strings.Trim(b, "[]")
	}
}

// WriteState atomically writes the instance state as 0600.
func WriteState(dataDir string, st *State) error {
	if st == nil {
		return fmt.Errorf("instance: nil state")
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("instance: mkdir: %w", err)
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("instance: marshal state: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dataDir, ".instance-*.tmp")
	if err != nil {
		return fmt.Errorf("instance: temp state: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("instance: chmod state: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("instance: write state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("instance: close state: %w", err)
	}
	if err := os.Rename(tmpName, StatePath(dataDir)); err != nil {
		return fmt.Errorf("instance: rename state: %w", err)
	}
	cleanup = false
	return nil
}

// ReadState reads instance.json. It returns an error satisfying
// errors.Is(err, os.ErrNotExist) when no state file exists.
func ReadState(dataDir string) (*State, error) {
	data, err := os.ReadFile(StatePath(dataDir))
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("instance: parse state: %w", err)
	}
	return &st, nil
}

// RemoveState deletes instance.json, ignoring a missing file.
func RemoveState(dataDir string) error {
	if err := os.Remove(StatePath(dataDir)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
