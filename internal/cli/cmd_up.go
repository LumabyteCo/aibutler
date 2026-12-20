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
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/instance"
	"github.com/LumabyteCo/aibutler/internal/localmodels"
)

type upOptions struct {
	autoPort     bool
	port         int
	noOpen       bool
	explicitPort bool
	model        string
	noModels     bool
	docker       bool
}

func parseUpOptions(args []string) (upOptions, error) {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	portSpec := fs.String("port", "auto", "port number or 'auto'")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	model := fs.String("model", "", "local chat model to provision (default llama3.2:3b)")
	noModels := fs.Bool("no-models", false, "skip Ollama detection and model provisioning")
	docker := fs.Bool("docker", false, "run AI Butler as a Docker Compose bundle instead of the native binary")
	if err := fs.Parse(args); err != nil {
		return upOptions{}, err
	}
	opts := upOptions{autoPort: true, noOpen: *noOpen, model: strings.TrimSpace(*model), noModels: *noModels, docker: *docker}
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
			if st.Docker != opts.docker {
				running := "native"
				if st.Docker {
					running = "Docker"
				}
				return fmt.Errorf("AI Butler is already running (%s, port %d). Stop it with `aibutler stop` before starting with a different mode.", running, st.Port)
			}
			if st.Docker {
				fmt.Fprintf(w, "AI Butler is already running in Docker (v%s).\nWebChat: %s\n", st.Version, instance.HandoffURL(st))
			} else {
				fmt.Fprintf(w, "AI Butler is already running (PID %d, v%s).\nWebChat: %s\n", st.PID, st.Version, instance.HandoffURL(st))
			}
			if err := openBrowser(instance.HandoffURL(st), opts.noOpen, w); err != nil {
				fmt.Fprintf(w, "Could not open browser automatically: %v\n", err)
			}
			return nil
		}
		if st.Docker {
			stopDockerInstance(st, w)
		}
		// Stale state from a dead/unresponsive process: let the child take
		// over; CmdRun's lock acquisition handles stale locks.
		_ = instance.RemoveState(dataDir)
	}
	if opts.docker {
		return cmdUpDocker(dataDir, opts, w)
	}

	// Fresh data dir (no config): detect/start Ollama, pull pinned models, and
	// write a minimal local-model config. Existing user configs are honored
	// untouched unless the user explicitly asks for --model? Keep untouched.
	cfgPath := ConfigPath(dataDir)
	configExists := false
	if _, err := os.Stat(cfgPath); err == nil {
		configExists = true
	}
	var ollamaRT *managedOllama
	keepOllama := false
	if !opts.noModels && !configExists {
		rt, err := provisionLocalModels(dataDir, opts.model, w)
		if err != nil {
			// Keep the app launchable even if no local model can be prepared
			// (offline first run, unsupported Ollama, etc.): start the UI and
			// let the user configure a provider from the browser.
			fmt.Fprintf(w, "Warning: local model provisioning failed: %v\nContinuing startup without auto-configured local models.\n", err)
		} else {
			ollamaRT = rt
			defer func() {
				if !keepOllama {
					stopManagedOllamaProc(ollamaRT)
				}
			}()
			if err := config.WriteInitialLocalConfig(cfgPath, rt.chatModel, rt.baseURL, rt.embeddingModel); err != nil {
				fmt.Fprintf(w, "Warning: could not write initial config: %v\nContinuing startup.\n", err)
			} else {
				emb := rt.embeddingModel
				if emb == "" {
					emb = "none"
				}
				fmt.Fprintf(w, "Config: created %s (local Ollama %s, chat %s, embeddings %s)\n", cfgPath, rt.baseURL, rt.chatModel, emb)
			}
		}
	} else if opts.noModels {
		fmt.Fprintln(w, "Models: skipped (--no-models).")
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
	if ollamaRT != nil {
		overrides["AIBUTLER_OLLAMA_URL"] = ollamaRT.baseURL
		if ollamaRT.managed {
			overrides["AIBUTLER_OLLAMA_PID"] = strconv.Itoa(ollamaRT.pid)
			overrides["AIBUTLER_OLLAMA_MANAGED"] = "1"
		}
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

	keepOllama = true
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
	if st.Docker {
		fmt.Fprintf(w, "AI Butler is running (Docker)\n  Version: %s\n  URL: %s\n  Handoff: %s\n  Compose: %s\n",
			st.Version, st.URL, instance.HandoffURL(st), st.ComposeFile)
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
	if st.Docker {
		if err := stopDockerInstance(st, w); err != nil {
			return err
		}
		_ = instance.RemoveState(dataDir)
		_ = os.Remove(instance.LockPath(dataDir))
		fmt.Fprintln(w, "AI Butler (Docker) stopped.")
		return nil
	}
	if !instance.ProcessAlive(st.PID) || instance.LockOwner(dataDir) != st.PID {
		stopManagedOllamaFromState(st, w)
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
			stopManagedOllamaFromState(st, w)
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
	var instState *instance.State
	if st, err := instance.ReadState(dataDir); err == nil {
		instState = st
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

	ollamaBase := localmodels.DefaultBaseURL
	if instState != nil && instState.OllamaURL != "" {
		ollamaBase = instState.OllamaURL
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	if resp, err := client.Get(strings.TrimRight(ollamaBase, "/") + "/api/tags"); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			fmt.Fprintf(w, "  Ollama: reachable at %s\n", ollamaBase)
		} else {
			fmt.Fprintf(w, "  Ollama: /api/tags returned HTTP %d\n", resp.StatusCode)
		}
	} else {
		fmt.Fprintf(w, "  Ollama: not reachable at %s (%v) — start Ollama or configure a cloud provider\n", ollamaBase, err)
	}

	if bin, ok := localmodels.FindRuntimeBinary(dataDir); ok {
		fmt.Fprintf(w, "  Ollama runtime: %s\n", bin)
	}
	if fi, err := os.Stat(instance.LogPath(dataDir)); err == nil {
		fmt.Fprintf(w, "  Log: %s (%d bytes)\n", instance.LogPath(dataDir), fi.Size())
	} else {
		fmt.Fprintf(w, "  Log: %s (none yet)\n", instance.LogPath(dataDir))
	}
	return nil
}

// findOllamaBinary and installOllama are variables for tests; production
// uses the verified GitHub release installer.
var (
	findOllamaBinary = localmodels.FindBinary
	installOllama    = localmodels.InstallOllama
)

type managedOllama struct {
	baseURL        string
	pid            int
	managed        bool
	chatModel      string
	embeddingModel string
}

func discoverOllamaBaseURL() string {
	if host := strings.TrimSpace(os.Getenv("OLLAMA_HOST")); host != "" {
		if !strings.Contains(host, "://") {
			host = "http://" + host
		}
		return localmodels.NormalizeBaseURL(host)
	}
	return localmodels.DefaultBaseURL
}

// provisionLocalModels reuses an existing Ollama or starts a user-level
// loopback `ollama serve` on a free port, then ensures the pinned chat +
// embedding models are present. It never installs Ollama or uses sudo.
func provisionLocalModels(dataDir, chatModel string, w io.Writer) (*managedOllama, error) {
	ctx := context.Background()
	base := discoverOllamaBaseURL()
	rt := &managedOllama{baseURL: base, chatModel: chatModel}
	client := localmodels.NewClient(base)

	if err := client.Reachable(ctx); err == nil {
		fmt.Fprintf(w, "Ollama: using existing instance at %s\n", base)
	} else {
		bin, ok := localmodels.FindRuntimeBinary(dataDir)
		if ok {
			fmt.Fprintf(w, "Ollama: using installed runtime at %s\n", bin)
		} else if found, err := findOllamaBinary(); err == nil {
			bin = found
		} else {
			if os.Getenv("AIBUTLER_NO_OLLAMA_DOWNLOAD") == "1" {
				return nil, fmt.Errorf("%w — automatic install disabled by AIBUTLER_NO_OLLAMA_DOWNLOAD; install Ollama from https://ollama.com/download or rerun with --no-models", err)
			}
			fmt.Fprintln(w, "Ollama: not installed — downloading the official release (SHA-256 verified, user-level)...")
			res, ierr := installOllama(ctx, dataDir, ollamaInstallProgressPrinter(w))
			if ierr != nil {
				return nil, fmt.Errorf("Ollama is not installed and automatic install failed: %w — install Ollama from https://ollama.com/download, or rerun with --no-models and configure a cloud provider", ierr)
			}
			fmt.Fprintf(w, "Ollama: installed %s at %s\n", res.Version, res.BinaryPath)
			bin = res.BinaryPath
		}
		ln, port, err := instance.ListenAuto("127.0.0.1", 11434, 50)
		if err != nil {
			return nil, err
		}
		_ = ln.Close()
		logPath := filepath.Join(dataDir, "ollama.log")
		lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return nil, fmt.Errorf("open ollama log: %w", err)
		}
		cmd := exec.Command(bin, "serve")
		cmd.Env = envWithOverrides(map[string]string{"OLLAMA_HOST": "127.0.0.1:" + strconv.Itoa(port)})
		cmd.Stdout = lf
		cmd.Stderr = lf
		detachCommand(cmd)
		if err := cmd.Start(); err != nil {
			_ = lf.Close()
			return nil, fmt.Errorf("start managed Ollama: %w", err)
		}
		_ = lf.Close()
		base = "http://127.0.0.1:" + strconv.Itoa(port)
		rt.baseURL, rt.pid, rt.managed = base, cmd.Process.Pid, true
		if err := waitForOllama(ctx, localmodels.NewClient(base), 20*time.Second); err != nil {
			stopManagedOllamaProc(rt)
			return nil, err
		}
		fmt.Fprintf(w, "Ollama: started managed instance at %s (PID %d, log %s)\n", base, rt.pid, logPath)
		client = localmodels.NewClient(base)
	}

	progress := modelProgressPrinter(w)
	chatResolved, warns, err := localmodels.EnsureFirst(ctx, client, localmodels.ChatSpecs(chatModel), progress)
	for _, warn := range warns {
		fmt.Fprintf(w, "  note: %s\n", warn)
	}
	if err != nil {
		// Last resort for "always launch": any installed non-embedding model,
		// even if it is not in the curated catalog.
		if tags, terr := client.Tags(ctx); terr == nil {
			if name, ok := localmodels.FirstInstalledChat(tags); ok {
				if res, w2, err2 := localmodels.EnsureFirst(ctx, client, []localmodels.Spec{{Name: name, Role: "chat"}}, progress); err2 == nil {
					for _, warn := range w2 {
						fmt.Fprintf(w, "  note: %s\n", warn)
					}
					fmt.Fprintf(w, "  warning: using installed fallback model %s (not in curated catalog)\n", res.Name)
					chatResolved = res
					err = nil
				}
			}
		}
	}
	if err != nil {
		if rt.managed {
			stopManagedOllamaProc(rt)
		}
		return nil, fmt.Errorf("provision chat model: %w", err)
	}
	rt.chatModel = chatResolved.Name

	embResolved, embWarns, embErr := localmodels.EnsureFirst(ctx, client, localmodels.EmbeddingSpecs(), progress)
	for _, warn := range embWarns {
		fmt.Fprintf(w, "  note: %s\n", warn)
	}
	if embErr != nil {
		fmt.Fprintf(w, "  warning: no embedding model available (%v); chat will work, vector memory waits for one\n", embErr)
	} else {
		rt.embeddingModel = embResolved.Name
	}
	if rt.embeddingModel != "" {
		fmt.Fprintf(w, "Models ready: chat=%s, embeddings=%s\n", rt.chatModel, rt.embeddingModel)
	} else {
		fmt.Fprintf(w, "Models ready: chat=%s (no embeddings)\n", rt.chatModel)
	}
	return rt, nil
}

func waitForOllama(ctx context.Context, c *localmodels.Client, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if time.Now().After(deadline) {
			if lastErr != nil {
				return fmt.Errorf("Ollama did not become ready: %w", lastErr)
			}
			return fmt.Errorf("Ollama did not become ready")
		}
		per, cancel := context.WithTimeout(ctx, time.Second)
		err := c.Reachable(per)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
		time.Sleep(200 * time.Millisecond)
	}
}

func modelProgressPrinter(w io.Writer) func(localmodels.Event) {
	lastStatus := map[string]string{}
	lastDecile := map[string]int64{}
	return func(ev localmodels.Event) {
		if ev.Total > 0 {
			pct := ev.Completed * 100 / ev.Total
			dec := pct / 10
			if lastDecile[ev.Model] != dec || lastStatus[ev.Model] != ev.Status {
				lastDecile[ev.Model] = dec
				lastStatus[ev.Model] = ev.Status
				fmt.Fprintf(w, "  %s: %s %d%%\n", ev.Model, ev.Status, pct)
			}
			return
		}
		if lastStatus[ev.Model] == ev.Status {
			return
		}
		lastStatus[ev.Model] = ev.Status
		switch ev.Status {
		case "present":
			fmt.Fprintf(w, "  %s: already installed\n", ev.Model)
		case "ready":
			fmt.Fprintf(w, "  %s: ready\n", ev.Model)
		default:
			fmt.Fprintf(w, "  %s: %s\n", ev.Model, ev.Status)
		}
	}
}

func stopManagedOllamaProc(rt *managedOllama) {
	if rt == nil || !rt.managed || rt.pid <= 0 {
		return
	}
	if !instance.ProcessAlive(rt.pid) {
		return
	}
	if p, err := os.FindProcess(rt.pid); err == nil {
		_ = terminateProcess(p)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && instance.ProcessAlive(rt.pid) {
		time.Sleep(100 * time.Millisecond)
	}
	if instance.ProcessAlive(rt.pid) {
		if p, err := os.FindProcess(rt.pid); err == nil {
			_ = p.Kill()
		}
	}
}

func stopManagedOllamaFromState(st *instance.State, w io.Writer) {
	if st == nil || !st.OllamaManaged || st.OllamaPID <= 0 {
		return
	}
	if !instance.ProcessAlive(st.OllamaPID) {
		return
	}
	stopManagedOllamaProc(&managedOllama{pid: st.OllamaPID, managed: true})
	fmt.Fprintln(w, "Stopped managed Ollama.")
}

// ollamaInstallProgressPrinter reports Ollama download progress without
// drowning the terminal in per-chunk lines.
func ollamaInstallProgressPrinter(w io.Writer) localmodels.InstallProgress {
	lastStage := ""
	lastDecile := int64(-1)
	return func(stage string, done, total int64) {
		if stage != "download" {
			if stage != lastStage {
				lastStage = stage
				switch stage {
				case "checksum":
					fmt.Fprintln(w, "  Ollama: release resolved; downloading...")
				case "extract":
					fmt.Fprintln(w, "  Ollama: SHA-256 verified; extracting...")
				}
			}
			return
		}
		var pct int64 = -1
		if total > 0 {
			pct = done * 100 / total
		}
		dec := pct / 10
		if dec != lastDecile || lastStage != "download" {
			lastDecile = dec
			lastStage = "download"
			if total > 0 {
				fmt.Fprintf(w, "  Ollama download: %d%% (%d/%d MB)\n", pct, done>>20, total>>20)
			} else {
				fmt.Fprintf(w, "  Ollama download: %d MB\n", done>>20)
			}
		}
	}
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
