package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/service"
)

type serviceTestRunner struct {
	calls [][]string
}

func (r *serviceTestRunner) run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return "", nil
}

func (r *serviceTestRunner) lookPath(name string) (string, error) {
	if name == "systemctl" {
		return "/usr/bin/systemctl", nil
	}
	return "", errors.New("not found")
}

func TestCmdServiceInstallStatusRestartUninstall(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "data")
	runner := &serviceTestRunner{}
	oldNew := newServiceManager
	newServiceManager = func(_ string) (*service.Manager, error) {
		return service.New(service.Config{
			GOOS:       "linux",
			HomeDir:    home,
			DataDir:    dataDir,
			Executable: "/home/test/.local/bin/aibutler",
			Runner:     runner.run,
			LookPath:   runner.lookPath,
		})
	}
	t.Cleanup(func() { newServiceManager = oldNew })

	var buf bytes.Buffer
	if err := CmdService(dataDir, []string{"install", "--no-start"}, &buf); err != nil {
		t.Fatalf("install: %v\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), "Auto-start installed (systemd-user)") || !strings.Contains(buf.String(), "aibutler.service") {
		t.Errorf("install output = %s", buf.String())
	}
	unitPath := filepath.Join(home, ".config", "systemd", "user", "aibutler.service")
	if _, err := os.Stat(unitPath); err != nil {
		t.Fatalf("unit not written: %v", err)
	}
	hasRestart := false
	for _, c := range runner.calls {
		if len(c) >= 3 && c[0] == "systemctl" && c[2] == "restart" {
			hasRestart = true
		}
	}
	if hasRestart {
		t.Errorf("--no-start should not restart service: %v", runner.calls)
	}

	buf.Reset()
	if err := CmdService(dataDir, []string{"status"}, &buf); err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(buf.String(), "Installed: yes") {
		t.Errorf("status output = %s", buf.String())
	}
	buf.Reset()
	if err := CmdService(dataDir, []string{"restart"}, &buf); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if !strings.Contains(buf.String(), "Service restart requested") {
		t.Errorf("restart output = %s", buf.String())
	}
	buf.Reset()
	if err := CmdService(dataDir, []string{"uninstall"}, &buf); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Error("unit file still exists after uninstall")
	}
	if err := CmdService(dataDir, []string{"start"}, &buf); err == nil {
		t.Error("start after uninstall should fail")
	}
	if err := CmdService(dataDir, []string{"bogus"}, &buf); err == nil {
		t.Error("unknown service subcommand should fail")
	}
}

func TestCmdUpdateRejectsBadArgs(t *testing.T) {
	var buf bytes.Buffer
	if err := CmdUpdate(&buf, []string{"--version", "bad/ver"}); err == nil {
		t.Error("expected invalid version error")
	}
	if err := CmdUpdate(&buf, []string{"extra"}); err == nil {
		t.Error("expected unexpected argument error")
	}
}
