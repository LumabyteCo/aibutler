package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/instance"
)

type upOptions struct {
	autoPort     bool
	port         int
	noOpen       bool
	explicitPort bool
}

func parseUpOptions(args []string) (upOptions, error) {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	portSpec := fs.String("port", "auto", "port number or 'auto'")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	if err := fs.Parse(args); err != nil {
		return upOptions{}, err
	}
	opts := upOptions{autoPort: true, noOpen: *noOpen}
	spec := strings.TrimSpace(strings.ToLower(*portSpec))
	if spec == "" || spec == "auto" {
		return opts, nil
	}
	n, err := strconv.Atoi(spec)
	if err != nil || n < 1 || n > 65535 {
		return upOptions{}, fmt.Errorf("invalid --port %q (use 'auto' or a number 1-65535)", *portSpec)
	}
	opts.autoPort = false
	opts.port = n
	opts.explicitPort = true
	return opts, nil
}

// envWithOverrides returns os.Environ with overridden keys replaced.
func envWithOverrides(overrides map[string]string) []string {
	skip := make(map[string]bool, len(overrides))
	for k := range overrides {
		skip[k] = true
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i >= 0 && skip[kv[:i]] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

// CmdUp is the one-command bootstrap: start a detached `run` child if no
// healthy instance exists, wait for state + instance-verified health, then
// print and open the browser handoff URL.
func CmdUp(dataDir string, args []string, w io.Writer) error {
	opts, err := parseUpOptions(args)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	if st, err := instance.ReadState(dataDir); err == nil {
		if herr := instance.CheckHealth(context.Background(), st.URL, st.InstanceID, 2*time.Second); herr == nil {
			fmt.Fprintf(w, "AI Butler is already running (PID %d, v%s).\nWebChat: %s\n", st.PID, st.Version, instance.HandoffURL(st))
			if err := openBrowser(instance.HandoffURL(st), opts.noOpen, w); err != nil {
				fmt.Fprintf(w, "Could not open browser automatically: %v\n", err)
			}
			return nil
		}
		// Stale state from a dead/unresponsive process: let the child take
		// over; CmdRun's lock acquisition handles stale locks.
		_ = instance.RemoveState(dataDir)
	}

	instanceID, err := instance.NewToken()
	if err != nil {
		return err
	}
	handoffToken, err := instance.NewToken()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate aibutler binary: %w", err)
	}

	logPath := instance.LogPath(dataDir)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("open log %s: %w", logPath, err)
	}

	overrides := map[string]string{
		"AIBUTLER_DATA":          dataDir,
		"AIBUTLER_INSTANCE_ID":   instanceID,
		"AIBUTLER_HANDOFF_TOKEN": handoffToken,
	}
	if opts.autoPort {
		overrides["AIBUTLER_AUTO_PORT"] = "1"
		overrides["AIBUTLER_WEB_PORT"] = ""
	} else {
		overrides["AIBUTLER_AUTO_PORT"] = "0"
		overrides["AIBUTLER_WEB_PORT"] = strconv.Itoa(opts.port)
	}

	cmd := exec.Command(exe, "run")
	cmd.Env = envWithOverrides(overrides)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detachCommand(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start AI Butler: %w", err)
	}
	_ = logFile.Close()

	// Wait for the child to publish state and answer as this instance.
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(20 * time.Second)
	var st *instance.State
	for {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return fmt.Errorf("AI Butler did not become ready within 20s; see %s", logPath)
		}
		if s, err := instance.ReadState(dataDir); err == nil && s.InstanceID == instanceID {
			if instance.CheckHealth(context.Background(), s.URL, instanceID, time.Second) == nil {
				st = s
				break
			}
		}
		select {
		case err := <-exited:
			if err == nil {
				return fmt.Errorf("AI Butler exited before becoming ready (see %s)", logPath)
			}
			return fmt.Errorf("AI Butler exited before becoming ready: %v (see %s)", err, logPath)
		case <-time.After(100 * time.Millisecond):
		}
	}

	handoffURL := instance.HandoffURL(st)
	fmt.Fprintf(w, "AI Butler is running (PID %d, v%s).\nWebChat: %s\nLog file: %s\n", st.PID, st.Version, handoffURL, logPath)
	if err := openBrowser(handoffURL, opts.noOpen, w); err != nil {
		fmt.Fprintf(w, "Could not open browser automatically: %v\n", err)
	}
	return nil
}

// CmdStatus reports the recorded instance state and its health.
func CmdStatus(dataDir string, _ []string, w io.Writer) error {
	st, err := instance.ReadState(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(w, "AI Butler is not running (%s has no instance state).\n", dataDir)
			return nil
		}
		return err
	}
	if err := instance.CheckHealth(context.Background(), st.URL, st.InstanceID, 2*time.Second); err != nil {
		fmt.Fprintf(w, "AI Butler is not responding (stale state: PID %d, port %d). Run `aibutler stop` or `aibutler up`.\n", st.PID, st.Port)
		return nil
	}
	fmt.Fprintf(w, "AI Butler is running\n  Version: %s\n  PID: %d\n  URL: %s\n  Handoff: %s\n  Log: %s\n",
		st.Version, st.PID, st.URL, instance.HandoffURL(st), instance.LogPath(dataDir))
	return nil
}

// CmdStop terminates the recorded instance (if alive) and clears state.
func CmdStop(dataDir string, _ []string, w io.Writer) error {
	st, err := instance.ReadState(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(w, "AI Butler is not running.")
			return nil
		}
		return err
	}
	if !instance.ProcessAlive(st.PID) || instance.LockOwner(dataDir) != st.PID {
		_ = instance.RemoveState(dataDir)
		_ = os.Remove(instance.LockPath(dataDir))
		fmt.Fprintln(w, "AI Butler was not running; cleared stale state.")
		return nil
	}
	proc, err := os.FindProcess(st.PID)
	if err != nil {
		return fmt.Errorf("find process %d: %w", st.PID, err)
	}
	if err := terminateProcess(proc); err != nil {
		return fmt.Errorf("stop process %d: %w", st.PID, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !instance.ProcessAlive(st.PID) {
			_ = instance.RemoveState(dataDir)
			_ = os.Remove(instance.LockPath(dataDir))
			fmt.Fprintln(w, "AI Butler stopped.")
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for PID %d to stop", st.PID)
}

func terminateProcess(p *os.Process) error {
	if runtime.GOOS == "windows" {
		return p.Kill()
	}
	return p.Signal(syscall.SIGTERM)
}

// CmdDoctor prints redacted diagnostics for the local instance.
func CmdDoctor(dataDir string, _ []string, w io.Writer) error {
	fmt.Fprintf(w, "AI Butler doctor\n  Version: %s\n  Data dir: %s\n", Version, dataDir)
	if fi, err := os.Stat(dataDir); err == nil {
		fmt.Fprintf(w, "  Data dir mode: %04o\n", fi.Mode().Perm())
	} else {
		fmt.Fprintf(w, "  Data dir: missing (%v)\n", err)
	}

	cfgPath := ConfigPath(dataDir)
	cfg := config.Default()
	if _, err := os.Stat(cfgPath); err == nil {
		if loaded, err := config.Load(cfgPath); err != nil {
			fmt.Fprintf(w, "  Config: INVALID (%v)\n", err)
		} else {
			cfg = loaded
			fmt.Fprintf(w, "  Config: %s (ok)\n", cfgPath)
		}
	} else {
		fmt.Fprintf(w, "  Config: %s (not found — defaults apply)\n", cfgPath)
	}

	bind := cfg.Configurations.Web.BindAddress
	port := cfg.Configurations.Web.Port
	if port <= 0 {
		port = instance.DefaultPort
	}

	running := false
	if st, err := instance.ReadState(dataDir); err == nil {
		if err := instance.CheckHealth(context.Background(), st.URL, st.InstanceID, 2*time.Second); err == nil {
			running = true
			bind, port = st.Bind, st.Port
			fmt.Fprintf(w, "  Instance: running (PID %d, port %d, v%s)\n", st.PID, st.Port, st.Version)
		} else {
			fmt.Fprintf(w, "  Instance: stale state (PID %d, port %d not responding)\n", st.PID, st.Port)
		}
	} else {
		fmt.Fprintln(w, "  Instance: not running")
	}
	if !running {
		if ln, _, err := instance.Listen(bind, port); err == nil {
			_ = ln.Close()
			fmt.Fprintf(w, "  Port %d on %s: free\n", port, bind)
		} else {
			fmt.Fprintf(w, "  Port %d on %s: busy (%v)\n", port, bind, err)
		}
	}

	client := &http.Client{Timeout: 1500 * time.Millisecond}
	if resp, err := client.Get("http://127.0.0.1:11434/api/tags"); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			fmt.Fprintln(w, "  Ollama: reachable at http://127.0.0.1:11434")
		} else {
			fmt.Fprintf(w, "  Ollama: /api/tags returned HTTP %d\n", resp.StatusCode)
		}
	} else {
		fmt.Fprintf(w, "  Ollama: not reachable (%v) — start Ollama or configure a cloud provider\n", err)
	}

	if fi, err := os.Stat(instance.LogPath(dataDir)); err == nil {
		fmt.Fprintf(w, "  Log: %s (%d bytes)\n", instance.LogPath(dataDir), fi.Size())
	} else {
		fmt.Fprintf(w, "  Log: %s (none yet)\n", instance.LogPath(dataDir))
	}
	return nil
}

// openBrowser opens a validated local URL unless disabled, non-interactive,
// or in an SSH session (where it prints a tunnel hint instead).
func openBrowser(rawURL string, noOpen bool, w io.Writer) error {
	if noOpen || os.Getenv("AIBUTLER_NO_BROWSER") == "1" {
		return nil
	}
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		if u, err := url.Parse(rawURL); err == nil {
			host := u.Hostname()
			port := u.Port()
			if host == "" {
				host = "127.0.0.1"
			}
			fmt.Fprintf(w, "SSH session detected — forward the port: ssh -L %s:127.0.0.1:%s <this-host>\n", port, port)
		}
		return nil
	}
	if !stdoutIsTerminal() {
		return nil
	}
	var name string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		name, args = "open", []string{rawURL}
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", rawURL}
	default:
		name, args = "xdg-open", []string{rawURL}
	}
	if _, err := exec.LookPath(name); err != nil {
		log.Printf("up: browser launcher %q not found; open the URL above manually", name)
		return nil
	}
	return exec.Command(name, args...).Start()
}

func stdoutIsTerminal() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
