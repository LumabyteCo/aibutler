// Package service manages user-level auto-start for AI Butler without sudo or
// admin rights: systemd --user on Linux, a LaunchAgent on macOS, and a
// logon Scheduled Task on Windows.
package service

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const (
	// LinuxUnitName is the systemd --user unit name.
	LinuxUnitName = "aibutler.service"
	// DarwinLabel is the LaunchAgent label.
	DarwinLabel = "dev.aibutler.agent"
	// WindowsTaskName is the Task Scheduler task name.
	WindowsTaskName = "AI Butler"
)

// CommandRunner executes a command and returns its combined output.
type CommandRunner func(name string, args ...string) (string, error)

// Config configures a Manager. Fields are exported for tests and for callers
// that need to simulate another platform.
type Config struct {
	GOOS         string
	HomeDir      string
	DataDir      string
	Executable   string
	ExtraEnv     map[string]string
	UID          int
	ConfigHome   string // XDG_CONFIG_HOME (Linux)
	LocalAppData string // LOCALAPPDATA (Windows)
	Runner       CommandRunner
	LookPath     func(string) (string, error)
}

// Manager writes and controls the per-user service definition.
type Manager struct {
	cfg      Config
	runner   CommandRunner
	lookPath func(string) (string, error)
}

// Status reports the installed/active state of the service.
type Status struct {
	Manager   string `json:"manager"`
	Path      string `json:"path"`
	Installed bool   `json:"installed"`
	Active    bool   `json:"active"`
	Enabled   bool   `json:"enabled"`
}

// New creates a Manager, filling in sensible defaults for a test or caller.
func New(cfg Config) (*Manager, error) {
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.HomeDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("service: home dir: %w", err)
		}
		cfg.HomeDir = home
	}
	if cfg.DataDir == "" {
		return nil, fmt.Errorf("service: data dir is required")
	}
	if cfg.Executable == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("service: locate executable: %w", err)
		}
		cfg.Executable = exe
	}
	if cfg.GOOS == runtime.GOOS {
		if abs, err := filepath.Abs(cfg.Executable); err == nil {
			cfg.Executable = abs
		}
		if abs, err := filepath.Abs(cfg.DataDir); err == nil {
			cfg.DataDir = abs
		}
	}
	if cfg.Runner == nil {
		cfg.Runner = func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			return string(out), err
		}
	}
	if cfg.LookPath == nil {
		cfg.LookPath = exec.LookPath
	}
	return &Manager{cfg: cfg, runner: cfg.Runner, lookPath: cfg.LookPath}, nil
}

// Current builds a Manager for the running user and platform.
func Current(dataDir string) (*Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("service: locate executable: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("service: home dir: %w", err)
	}
	extra := map[string]string{}
	for _, key := range []string{
		"AIBUTLER_CONFIG",
		"OLLAMA_HOST",
		"AIBUTLER_NO_OLLAMA_DOWNLOAD",
	} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			extra[key] = v
		}
	}
	return New(Config{
		GOOS:         runtime.GOOS,
		HomeDir:      home,
		DataDir:      dataDir,
		Executable:   exe,
		ExtraEnv:     extra,
		UID:          os.Getuid(),
		ConfigHome:   os.Getenv("XDG_CONFIG_HOME"),
		LocalAppData: os.Getenv("LOCALAPPDATA"),
	})
}

// ManagerName returns the platform service manager kind.
func (m *Manager) ManagerName() string {
	switch m.cfg.GOOS {
	case "linux":
		return "systemd-user"
	case "darwin":
		return "launchd"
	case "windows":
		return "schtasks"
	default:
		return "unsupported"
	}
}

// Path returns the unit/plist/script path for the platform.
func (m *Manager) Path() string {
	switch m.cfg.GOOS {
	case "linux":
		base := strings.TrimSpace(m.cfg.ConfigHome)
		if base == "" {
			base = filepath.Join(m.cfg.HomeDir, ".config")
		}
		return filepath.Join(base, "systemd", "user", LinuxUnitName)
	case "darwin":
		return filepath.Join(m.cfg.HomeDir, "Library", "LaunchAgents", DarwinLabel+".plist")
	case "windows":
		base := strings.TrimSpace(m.cfg.LocalAppData)
		if base == "" {
			base = filepath.Join(m.cfg.HomeDir, "AppData", "Local")
		}
		return filepath.Join(base, "aibutler", "aibutler-service.cmd")
	default:
		return ""
	}
}

func sortedEnv(dataDir string, extra map[string]string) [][2]string {
	merged := map[string]string{"AIBUTLER_DATA": dataDir}
	for k, v := range extra {
		if strings.TrimSpace(k) == "" || k == "AIBUTLER_DATA" {
			continue
		}
		merged[k] = v
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, [2]string{k, merged[k]})
	}
	return out
}

func linuxEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, `%`, `%%`)
	return s
}

// LinuxUnit renders a systemd --user unit that runs `aibutler run` in the
// foreground under systemd supervision.
func LinuxUnit(executable, dataDir string, extra map[string]string) string {
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=AI Butler local agent\n")
	b.WriteString("After=network-online.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	fmt.Fprintf(&b, "ExecStart=\"%s\" run\n", linuxEscape(executable))
	for _, kv := range sortedEnv(dataDir, extra) {
		fmt.Fprintf(&b, "Environment=\"%s=%s\"\n", linuxEscape(kv[0]), linuxEscape(kv[1]))
	}
	b.WriteString("Restart=on-failure\n")
	b.WriteString("RestartSec=5\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=default.target\n")
	return b.String()
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

// DarwinPlist renders a LaunchAgent plist that runs `aibutler run` at login
// and restarts on non-zero exits.
func DarwinPlist(executable, dataDir, logPath string, extra map[string]string) string {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	fmt.Fprintf(&b, "  <key>Label</key>\n  <string>%s</string>\n", DarwinLabel)
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n")
	fmt.Fprintf(&b, "    <string>%s</string>\n", xmlEscape(executable))
	b.WriteString("    <string>run</string>\n  </array>\n")
	b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
	for _, kv := range sortedEnv(dataDir, extra) {
		fmt.Fprintf(&b, "    <key>%s</key>\n    <string>%s</string>\n", xmlEscape(kv[0]), xmlEscape(kv[1]))
	}
	b.WriteString("  </dict>\n")
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	b.WriteString("  <key>KeepAlive</key>\n  <dict>\n    <key>SuccessfulExit</key>\n    <false/>\n  </dict>\n")
	b.WriteString("  <key>ThrottleInterval</key>\n  <integer>5</integer>\n")
	if logPath != "" {
		fmt.Fprintf(&b, "  <key>StandardOutPath</key>\n  <string>%s</string>\n", xmlEscape(logPath))
		fmt.Fprintf(&b, "  <key>StandardErrorPath</key>\n  <string>%s</string>\n", xmlEscape(logPath))
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

func cmdEscape(s string) string {
	// Inside a batch file, percent signs begin variable expansion.
	return strings.ReplaceAll(s, "%", "%%")
}

// WindowsServiceScript renders the batch wrapper launched by Task Scheduler
// at logon. It sets the data/env variables and runs `aibutler run`.
func WindowsServiceScript(executable, dataDir string, extra map[string]string) string {
	var b strings.Builder
	b.WriteString("@echo off\r\n")
	for _, kv := range sortedEnv(dataDir, extra) {
		fmt.Fprintf(&b, "set \"%s=%s\"\r\n", kv[0], cmdEscape(kv[1]))
	}
	fmt.Fprintf(&b, "\"%s\" run\r\n", cmdEscape(executable))
	return b.String()
}

func (m *Manager) writeFile(path, content string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("service: create directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		return fmt.Errorf("service: write %s: %w", path, err)
	}
	return nil
}

// Install writes the user-level service definition, enables it at login, and
// optionally starts it now. It never invokes sudo or modifies system paths.
func (m *Manager) Install(startNow bool) (Status, error) {
	if m.cfg.GOOS != "linux" && m.cfg.GOOS != "darwin" && m.cfg.GOOS != "windows" {
		return Status{}, fmt.Errorf("service: unsupported platform %q", m.cfg.GOOS)
	}
	path := m.Path()
	if err := os.MkdirAll(m.cfg.DataDir, 0700); err != nil {
		return Status{}, fmt.Errorf("service: create data dir: %w", err)
	}
	switch m.cfg.GOOS {
	case "linux":
		content := LinuxUnit(m.cfg.Executable, m.cfg.DataDir, m.cfg.ExtraEnv)
		if err := m.writeFile(path, content, 0644); err != nil {
			return Status{}, err
		}
		if _, err := m.lookPath("systemctl"); err == nil {
			if _, err := m.runner("systemctl", "--user", "daemon-reload"); err != nil {
				return m.statusNoRun(), fmt.Errorf("service: systemctl --user daemon-reload: %w", err)
			}
			if _, err := m.runner("systemctl", "--user", "enable", LinuxUnitName); err != nil {
				return m.statusNoRun(), fmt.Errorf("service: systemctl --user enable: %w", err)
			}
			if startNow {
				if _, err := m.runner("systemctl", "--user", "restart", LinuxUnitName); err != nil {
					return m.statusNoRun(), fmt.Errorf("service: systemctl --user restart: %w", err)
				}
			}
		}
	case "darwin":
		logPath := filepath.Join(m.cfg.DataDir, "aibutler.log")
		content := DarwinPlist(m.cfg.Executable, m.cfg.DataDir, logPath, m.cfg.ExtraEnv)
		if err := m.writeFile(path, content, 0644); err != nil {
			return Status{}, err
		}
		if _, err := m.lookPath("launchctl"); err == nil {
			target := fmt.Sprintf("gui/%d/%s", m.cfg.UID, DarwinLabel)
			if startNow {
				_, _ = m.runner("launchctl", "bootout", target)
				if _, err := m.runner("launchctl", "bootstrap", fmt.Sprintf("gui/%d", m.cfg.UID), path); err != nil {
					return m.statusNoRun(), fmt.Errorf("service: launchctl bootstrap: %w", err)
				}
				_, _ = m.runner("launchctl", "enable", target)
			}
		}
	case "windows":
		content := WindowsServiceScript(m.cfg.Executable, m.cfg.DataDir, m.cfg.ExtraEnv)
		if err := m.writeFile(path, content, 0644); err != nil {
			return Status{}, err
		}
		if _, err := m.lookPath("schtasks"); err == nil {
			if _, err := m.runner("schtasks", "/Create", "/TN", WindowsTaskName, "/TR", `"`+path+`"`, "/SC", "ONLOGON", "/RL", "LIMITED", "/F"); err != nil {
				return m.statusNoRun(), fmt.Errorf("service: schtasks create: %w", err)
			}
			if startNow {
				if _, err := m.runner("schtasks", "/Run", "/TN", WindowsTaskName); err != nil {
					return m.statusNoRun(), fmt.Errorf("service: schtasks run: %w", err)
				}
			}
		}
	}
	return m.Status(), nil
}

// Uninstall stops/disables the service if possible and removes its file.
func (m *Manager) Uninstall() (Status, error) {
	path := m.Path()
	switch m.cfg.GOOS {
	case "linux":
		if _, err := m.lookPath("systemctl"); err == nil {
			_, _ = m.runner("systemctl", "--user", "disable", "--now", LinuxUnitName)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return m.statusNoRun(), fmt.Errorf("service: remove %s: %w", path, err)
		}
		if _, err := m.lookPath("systemctl"); err == nil {
			_, _ = m.runner("systemctl", "--user", "daemon-reload")
		}
	case "darwin":
		if _, err := m.lookPath("launchctl"); err == nil {
			_, _ = m.runner("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", m.cfg.UID, DarwinLabel))
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return m.statusNoRun(), fmt.Errorf("service: remove %s: %w", path, err)
		}
	case "windows":
		if _, err := m.lookPath("schtasks"); err == nil {
			_, _ = m.runner("schtasks", "/Delete", "/TN", WindowsTaskName, "/F")
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return m.statusNoRun(), fmt.Errorf("service: remove %s: %w", path, err)
		}
	default:
		return Status{}, fmt.Errorf("service: unsupported platform %q", m.cfg.GOOS)
	}
	return m.Status(), nil
}

// Start starts the installed service now.
func (m *Manager) Start() error {
	switch m.cfg.GOOS {
	case "linux":
		_, err := m.runner("systemctl", "--user", "start", LinuxUnitName)
		return err
	case "darwin":
		target := fmt.Sprintf("gui/%d/%s", m.cfg.UID, DarwinLabel)
		if _, err := m.runner("launchctl", "kickstart", "-k", target); err != nil {
			if _, berr := m.runner("launchctl", "bootstrap", fmt.Sprintf("gui/%d", m.cfg.UID), m.Path()); berr != nil {
				return err
			}
			_, err = m.runner("launchctl", "kickstart", "-k", target)
			return err
		}
		return nil
	case "windows":
		_, err := m.runner("schtasks", "/Run", "/TN", WindowsTaskName)
		return err
	default:
		return fmt.Errorf("service: unsupported platform %q", m.cfg.GOOS)
	}
}

// Stop stops the service without uninstalling it.
func (m *Manager) Stop() error {
	switch m.cfg.GOOS {
	case "linux":
		_, err := m.runner("systemctl", "--user", "stop", LinuxUnitName)
		return err
	case "darwin":
		_, err := m.runner("launchctl", "stop", fmt.Sprintf("gui/%d/%s", m.cfg.UID, DarwinLabel))
		return err
	case "windows":
		_, err := m.runner("schtasks", "/End", "/TN", WindowsTaskName)
		return err
	default:
		return fmt.Errorf("service: unsupported platform %q", m.cfg.GOOS)
	}
}

// Restart restarts the installed service.
func (m *Manager) Restart() error {
	switch m.cfg.GOOS {
	case "linux":
		_, err := m.runner("systemctl", "--user", "restart", LinuxUnitName)
		return err
	case "darwin":
		_, err := m.runner("launchctl", "kickstart", "-k", fmt.Sprintf("gui/%d/%s", m.cfg.UID, DarwinLabel))
		return err
	case "windows":
		_, _ = m.runner("schtasks", "/End", "/TN", WindowsTaskName)
		_, err := m.runner("schtasks", "/Run", "/TN", WindowsTaskName)
		return err
	default:
		return fmt.Errorf("service: unsupported platform %q", m.cfg.GOOS)
	}
}

func (m *Manager) statusNoRun() Status {
	path := m.Path()
	_, err := os.Stat(path)
	return Status{Manager: m.ManagerName(), Path: path, Installed: err == nil}
}

// Status inspects the local service definition and, when the platform tool
// is available, whether it is enabled/active.
func (m *Manager) Status() Status {
	st := m.statusNoRun()
	switch m.cfg.GOOS {
	case "linux":
		if _, err := m.lookPath("systemctl"); err == nil && st.Installed {
			if out, err := m.runner("systemctl", "--user", "is-active", LinuxUnitName); err == nil {
				st.Active = strings.TrimSpace(out) == "active"
			}
			if out, err := m.runner("systemctl", "--user", "is-enabled", LinuxUnitName); err == nil {
				st.Enabled = strings.TrimSpace(out) == "enabled"
			}
		}
	case "darwin":
		if _, err := m.lookPath("launchctl"); err == nil && st.Installed {
			if _, err := m.runner("launchctl", "print", fmt.Sprintf("gui/%d/%s", m.cfg.UID, DarwinLabel)); err == nil {
				st.Active = true
				st.Enabled = true
			}
		}
	case "windows":
		if _, err := m.lookPath("schtasks"); err == nil && st.Installed {
			if _, err := m.runner("schtasks", "/Query", "/TN", WindowsTaskName); err == nil {
				st.Enabled = true
			}
		}
	}
	return st
}

// UIDString is a small helper used in tests/diagnostics.
func (m *Manager) UIDString() string { return strconv.Itoa(m.cfg.UID) }
