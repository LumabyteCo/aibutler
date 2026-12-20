package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/LumabyteCo/aibutler/internal/instance"
	"github.com/LumabyteCo/aibutler/internal/service"
)

var newServiceManager = service.Current

// CmdService manages the per-user auto-start service:
//
//	aibutler service install [--no-start]
//	aibutler service uninstall
//	aibutler service status
//	aibutler service start|stop|restart
func CmdService(dataDir string, args []string, w io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: aibutler service <install [--no-start]|uninstall|status|start|stop|restart>")
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	m, err := newServiceManager(dataDir)
	if err != nil {
		return err
	}

	switch sub {
	case "install":
		startNow := true
		for _, arg := range args[1:] {
			switch arg {
			case "--no-start":
				startNow = false
			default:
				return fmt.Errorf("unknown service install flag %q", arg)
			}
		}
		alreadyRunning := false
		if startNow {
			if st, err := instance.ReadState(dataDir); err == nil {
				if instance.CheckHealth(context.Background(), st.URL, st.InstanceID, time.Second) == nil {
					startNow = false
					alreadyRunning = true
				}
			}
		}
		st, err := m.Install(startNow)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Auto-start installed (%s)\n  Unit: %s\n", st.Manager, st.Path)
		if alreadyRunning && !hasNoStartFlag(args[1:]) {
			fmt.Fprintln(w, "  AI Butler is already running; the service will take over at next login (or run `aibutler service restart`).")
		} else if startNow {
			fmt.Fprintln(w, "  Started by the service manager.")
		} else {
			fmt.Fprintln(w, "  Start at next login, or run `aibutler service start` now.")
		}
		if !st.Enabled {
			fmt.Fprintln(w, "  note: the platform service manager command was unavailable or did not report enabled state.")
		}
		return nil

	case "uninstall":
		if _, err := m.Uninstall(); err != nil {
			return err
		}
		fmt.Fprintf(w, "Auto-start removed (%s)\n  Unit: %s\n", m.ManagerName(), m.Path())
		return nil

	case "status":
		st := m.Status()
		fmt.Fprintf(w, "AI Butler service\n  Manager: %s\n  Unit: %s\n  Installed: %s\n  Enabled: %s\n  Active: %s\n",
			st.Manager, st.Path, yesNo(st.Installed), yesNo(st.Enabled), yesNo(st.Active))
		return nil

	case "start", "stop", "restart":
		st := m.Status()
		if !st.Installed {
			return fmt.Errorf("AI Butler service is not installed — run `aibutler service install` first")
		}
		var opErr error
		switch sub {
		case "start":
			opErr = m.Start()
		case "stop":
			opErr = m.Stop()
		case "restart":
			opErr = m.Restart()
		}
		if opErr != nil {
			return fmt.Errorf("service %s: %w", sub, opErr)
		}
		fmt.Fprintf(w, "Service %s requested.\n", sub)
		return nil

	default:
		return fmt.Errorf("unknown service command %q — use install, uninstall, status, start, stop, or restart", sub)
	}
}

func hasNoStartFlag(args []string) bool {
	for _, a := range args {
		if a == "--no-start" {
			return true
		}
	}
	return false
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
