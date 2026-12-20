package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recordingRunner struct {
	calls   [][]string
	outputs map[string]string
	errs    map[string]error
}

func callKey(name string, args ...string) string {
	return strings.Join(append([]string{name}, args...), " ")
}

func (r *recordingRunner) Run(name string, args ...string) (string, error) {
	line := append([]string{name}, args...)
	r.calls = append(r.calls, line)
	key := callKey(name, args...)
	if err := r.errs[key]; err != nil {
		return "", err
	}
	return r.outputs[key], nil
}

func (r *recordingRunner) has(name string, args ...string) bool {
	want := callKey(name, args...)
	for _, c := range r.calls {
		if strings.Join(c, " ") == want {
			return true
		}
	}
	return false
}

func (r *recordingRunner) assertNoSudo(t *testing.T) {
	t.Helper()
	for _, c := range r.calls {
		if len(c) > 0 && c[0] == "sudo" {
			t.Fatalf("service must never invoke sudo: %v", c)
		}
		for _, a := range c {
			if a == "sudo" {
				t.Fatalf("service must never invoke sudo: %v", c)
			}
		}
	}
}

func fakeLookPath(available ...string) func(string) (string, error) {
	set := map[string]bool{}
	for _, a := range available {
		set[a] = true
	}
	return func(name string) (string, error) {
		if set[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
}

func TestLinuxUnitInstallStatusUninstall(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	exe := filepath.Join(work, "My Apps", "aibutler")
	data := filepath.Join(work, "data dir")
	runner := &recordingRunner{
		outputs: map[string]string{
			"systemctl --user is-active aibutler.service":  "active\n",
			"systemctl --user is-enabled aibutler.service": "enabled\n",
		},
		errs: map[string]error{},
	}
	m, err := New(Config{
		GOOS:       "linux",
		HomeDir:    home,
		DataDir:    data,
		Executable: exe,
		ExtraEnv:   map[string]string{"OLLAMA_HOST": "http://127.0.0.1:11434", "AIBUTLER_CONFIG": "/tmp/config.yaml"},
		UID:        1000,
		Runner:     runner.Run,
		LookPath:   fakeLookPath("systemctl"),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(home, ".config", "systemd", "user", "aibutler.service")
	if m.Path() != wantPath {
		t.Fatalf("Path = %q, want %q", m.Path(), wantPath)
	}
	st, err := m.Install(true)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !st.Installed || !st.Active || !st.Enabled {
		t.Errorf("status after install = %+v", st)
	}
	content, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	unit := string(content)
	for _, want := range []string{
		`ExecStart="` + exe + `" run`,
		`Environment="AIBUTLER_DATA=` + data + `"`,
		`Environment="OLLAMA_HOST=http://127.0.0.1:11434"`,
		`Environment="AIBUTLER_CONFIG=/tmp/config.yaml"`,
		"Restart=on-failure",
		"WantedBy=default.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %q:\n%s", want, unit)
		}
	}
	if fi, _ := os.Stat(wantPath); fi.Mode().Perm() != 0644 {
		t.Errorf("unit mode = %04o, want 0644", fi.Mode().Perm())
	}
	for _, wantCall := range [][]string{
		{"systemctl", "--user", "daemon-reload"},
		{"systemctl", "--user", "enable", "aibutler.service"},
		{"systemctl", "--user", "restart", "aibutler.service"},
	} {
		if !runner.has(wantCall[0], wantCall[1:]...) {
			t.Errorf("missing command %v in %v", wantCall, runner.calls)
		}
	}
	if err := m.Restart(); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wantPath); !os.IsNotExist(err) {
		t.Error("unit file still exists after Uninstall")
	}
	if !runner.has("systemctl", "--user", "disable", "--now", "aibutler.service") {
		t.Errorf("Uninstall did not disable service: %v", runner.calls)
	}
	runner.assertNoSudo(t)
}

func TestLinuxInstallWithoutSystemctlStillWritesUnit(t *testing.T) {
	home := t.TempDir()
	runner := &recordingRunner{}
	m, err := New(Config{
		GOOS:       "linux",
		HomeDir:    home,
		DataDir:    filepath.Join(home, "data"),
		Executable: "/opt/aibutler/aibutler",
		Runner:     runner.Run,
		LookPath:   fakeLookPath(), // no systemctl
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := m.Install(true)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !st.Installed || st.Enabled {
		t.Errorf("status = %+v", st)
	}
	if len(runner.calls) != 0 {
		t.Errorf("expected no commands without systemctl, got %v", runner.calls)
	}
}

func TestDarwinPlistInstallStatusUninstall(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "data & state")
	exe := filepath.Join(home, "A & B", "aibutler")
	runner := &recordingRunner{
		outputs: map[string]string{"launchctl print gui/501/dev.aibutler.agent": "loaded"},
		errs:    map[string]error{},
	}
	m, err := New(Config{
		GOOS:       "darwin",
		HomeDir:    home,
		DataDir:    data,
		Executable: exe,
		ExtraEnv:   map[string]string{"OLLAMA_HOST": "http://127.0.0.1:11434"},
		UID:        501,
		Runner:     runner.Run,
		LookPath:   fakeLookPath("launchctl"),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(home, "Library", "LaunchAgents", "dev.aibutler.agent.plist")
	if m.Path() != wantPath {
		t.Fatalf("Path = %q, want %q", m.Path(), wantPath)
	}
	st, err := m.Install(true)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !st.Installed || !st.Active || !st.Enabled {
		t.Errorf("status after install = %+v", st)
	}
	content, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	plist := string(content)
	for _, want := range []string{
		"<string>dev.aibutler.agent</string>",
		"<string>" + xmlEscape(exe) + "</string>",
		"<string>run</string>",
		"<key>AIBUTLER_DATA</key>",
		"<string>" + xmlEscape(data) + "</string>",
		"<key>RunAtLoad</key>",
		"<key>SuccessfulExit</key>",
		"<key>StandardOutPath</key>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist missing %q:\n%s", want, plist)
		}
	}
	for _, wantCall := range [][]string{
		{"launchctl", "bootout", "gui/501/dev.aibutler.agent"},
		{"launchctl", "bootstrap", "gui/501", wantPath},
		{"launchctl", "enable", "gui/501/dev.aibutler.agent"},
	} {
		if !runner.has(wantCall[0], wantCall[1:]...) {
			t.Errorf("missing command %v in %v", wantCall, runner.calls)
		}
	}
	if err := m.Restart(); err != nil {
		t.Fatal(err)
	}
	if !runner.has("launchctl", "kickstart", "-k", "gui/501/dev.aibutler.agent") {
		t.Errorf("Restart did not kickstart: %v", runner.calls)
	}
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	if !runner.has("launchctl", "stop", "gui/501/dev.aibutler.agent") {
		t.Errorf("Stop did not stop: %v", runner.calls)
	}
	if _, err := m.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wantPath); !os.IsNotExist(err) {
		t.Error("plist still exists after Uninstall")
	}
	runner.assertNoSudo(t)
}

func TestWindowsServiceScriptInstallStatusUninstall(t *testing.T) {
	home := t.TempDir()
	runner := &recordingRunner{errs: map[string]error{}}
	m, err := New(Config{
		GOOS:       "windows",
		HomeDir:    home,
		DataDir:    `C:\Users\test\.aibutler`,
		Executable: `C:\Program Files\AI Butler\aibutler.exe`,
		ExtraEnv:   map[string]string{"AIBUTLER_CONFIG": `C:\Users\test\config.yaml`},
		Runner:     runner.Run,
		LookPath:   fakeLookPath("schtasks"),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(home, "AppData", "Local", "aibutler", "aibutler-service.cmd")
	if m.Path() != wantPath {
		t.Fatalf("Path = %q, want %q", m.Path(), wantPath)
	}
	st, err := m.Install(true)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !st.Installed || !st.Enabled {
		t.Errorf("status after install = %+v", st)
	}
	content, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	for _, want := range []string{
		"@echo off",
		`set "AIBUTLER_DATA=C:\Users\test\.aibutler"`,
		`set "AIBUTLER_CONFIG=C:\Users\test\config.yaml"`,
		`"C:\Program Files\AI Butler\aibutler.exe" run`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q:\n%s", want, script)
		}
	}
	if !runner.has("schtasks", "/Create", "/TN", WindowsTaskName, "/TR", `"`+wantPath+`"`, "/SC", "ONLOGON", "/RL", "LIMITED", "/F") {
		t.Errorf("missing schtasks create call: %v", runner.calls)
	}
	if !runner.has("schtasks", "/Run", "/TN", WindowsTaskName) {
		t.Errorf("missing schtasks run call: %v", runner.calls)
	}
	if err := m.Restart(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if !runner.has("schtasks", "/Delete", "/TN", WindowsTaskName, "/F") {
		t.Errorf("missing schtasks delete call: %v", runner.calls)
	}
	runner.assertNoSudo(t)
}

func TestUnsupportedPlatform(t *testing.T) {
	m, err := New(Config{GOOS: "plan9", HomeDir: t.TempDir(), DataDir: t.TempDir(), Executable: "/bin/aibutler"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Install(false); err == nil {
		t.Fatal("expected unsupported platform error")
	}
}
