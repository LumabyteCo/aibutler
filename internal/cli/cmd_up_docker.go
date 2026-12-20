package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/LumabyteCo/aibutler/internal/instance"
)

// runDockerCmd is a package variable so tests can simulate Docker/Compose
// without requiring a Docker daemon.
var runDockerCmd = func(ctx context.Context, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// dockerComposeYAML is the self-contained Compose bundle for `up --docker`.
// Secrets (instance ID, handoff token, vault passphrase) are substituted from
// the host environment at `docker compose` invocation time and are not stored
// in this file; the data volume is project-scoped by the compose project name.
func dockerComposeYAML() string {
	return `services:
  aibutler:
    image: ${AIBUTLER_DOCKER_IMAGE:-ghcr.io/lumabyteco/aibutler:latest}
    ports:
      - "127.0.0.1:${AIBUTLER_PORT:-3377}:3377"
    environment:
      AIBUTLER_DATA: /data
      AIBUTLER_WEB_BIND: "0.0.0.0"
      AIBUTLER_WEB_PORT: "3377"
      AIBUTLER_AUTO_PORT: "0"
      AIBUTLER_LOCAL_AUTH: "1"
      AIBUTLER_LOOPBACK_HOSTS_ONLY: "1"
      AIBUTLER_INSTANCE_ID: ${AIBUTLER_INSTANCE_ID:-}
      AIBUTLER_HANDOFF_TOKEN: ${AIBUTLER_HANDOFF_TOKEN:-}
      AIBUTLER_VAULT_PASSPHRASE: ${AIBUTLER_VAULT_PASSPHRASE:-}
      AIBUTLER_NO_BROWSER: "1"
    volumes:
      - aibutler-data:/data
    restart: unless-stopped
volumes:
  aibutler-data:
`
}

func dockerProjectName(dataDir string) string {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		abs = dataDir
	}
	sum := sha256.Sum256([]byte(abs))
	return "aibutler-" + hex.EncodeToString(sum[:4])
}

func dockerImageForVersion(version string) string {
	if override := strings.TrimSpace(os.Getenv("AIBUTLER_DOCKER_IMAGE")); override != "" {
		return override
	}
	v := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(version), "v"), "V")
	if v == "" || v == "0.0.0-dev" {
		return "ghcr.io/lumabyteco/aibutler:latest"
	}
	return "ghcr.io/lumabyteco/aibutler:" + v
}

func ensureDockerVaultPassphrase(dockerDir string) (string, error) {
	path := filepath.Join(dockerDir, "vault.passphrase")
	if data, err := os.ReadFile(path); err == nil {
		if pass := strings.TrimSpace(string(data)); pass != "" {
			return pass, nil
		}
	}
	pass, err := instance.NewToken()
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(pass+"\n"), 0600); err != nil {
		return "", fmt.Errorf("write vault passphrase: %w", err)
	}
	return pass, nil
}

func pickDockerPort(opts upOptions) (int, error) {
	if opts.autoPort {
		ln, port, err := instance.ListenAuto("127.0.0.1", instance.DefaultPort, instance.DefaultPortAttempts)
		if err != nil {
			return 0, err
		}
		_ = ln.Close()
		return port, nil
	}
	ln, port, err := instance.Listen("127.0.0.1", opts.port)
	if err != nil {
		return 0, fmt.Errorf("port %d is not available on 127.0.0.1: %w", opts.port, err)
	}
	_ = ln.Close()
	return port, nil
}

func cmdUpDocker(dataDir string, opts upOptions, w io.Writer) error {
	if opts.model != "" {
		return fmt.Errorf("--model is not supported with --docker; add a provider or model in the browser onboarding after startup")
	}
	ctx := context.Background()
	if out, err := runDockerCmd(ctx, os.Environ(), "compose", "version"); err != nil {
		return fmt.Errorf("Docker with Compose v2 is required for --docker: %v (%s)", err, strings.TrimSpace(out))
	}

	dockerDir := filepath.Join(dataDir, "docker")
	if err := os.MkdirAll(dockerDir, 0700); err != nil {
		return fmt.Errorf("create docker bundle dir: %w", err)
	}
	composePath := filepath.Join(dockerDir, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(dockerComposeYAML()), 0600); err != nil {
		return fmt.Errorf("write compose bundle: %w", err)
	}
	passphrase, err := ensureDockerVaultPassphrase(dockerDir)
	if err != nil {
		return err
	}
	port, err := pickDockerPort(opts)
	if err != nil {
		return err
	}
	instanceID, err := instance.NewToken()
	if err != nil {
		return err
	}
	handoffToken, err := instance.NewToken()
	if err != nil {
		return err
	}
	project := dockerProjectName(dataDir)
	composeEnv := envWithOverrides(map[string]string{
		"AIBUTLER_DOCKER_IMAGE":     dockerImageForVersion(Version),
		"AIBUTLER_PORT":             strconv.Itoa(port),
		"AIBUTLER_INSTANCE_ID":      instanceID,
		"AIBUTLER_HANDOFF_TOKEN":    handoffToken,
		"AIBUTLER_VAULT_PASSPHRASE": passphrase,
	})

	upCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if out, err := runDockerCmd(upCtx, composeEnv, "compose", "-p", project, "-f", composePath, "up", "-d", "--remove-orphans"); err != nil {
		return fmt.Errorf("docker compose up failed: %w\n%s", err, strings.TrimSpace(out))
	}

	baseURL := instance.BaseURL("127.0.0.1", port)
	deadline := time.Now().Add(90 * time.Second)
	var lastErr error
	for {
		if time.Now().After(deadline) {
			logs, _ := runDockerCmd(ctx, composeEnv, "compose", "-p", project, "-f", composePath, "logs", "--tail", "30")
			return fmt.Errorf("AI Butler container did not become ready within 90s (%v)\n%s", lastErr, strings.TrimSpace(logs))
		}
		if err := instance.CheckHealth(ctx, baseURL, instanceID, 2*time.Second); err == nil {
			break
		} else {
			lastErr = err
		}
		time.Sleep(500 * time.Millisecond)
	}

	st := &instance.State{
		Version:        Version,
		InstanceID:     instanceID,
		Bind:           "127.0.0.1",
		Port:           port,
		URL:            baseURL,
		HandoffToken:   handoffToken,
		StartedAt:      time.Now().UTC(),
		Docker:         true,
		ComposeFile:    composePath,
		ComposeProject: project,
	}
	if err := instance.WriteState(dataDir, st); err != nil {
		return fmt.Errorf("write instance state: %w", err)
	}
	handoffURL := instance.HandoffURL(st)
	fmt.Fprintf(w, "AI Butler is running in Docker (v%s).\nWebChat: %s\nCompose file: %s\n", Version, handoffURL, composePath)
	if err := openBrowser(handoffURL, opts.noOpen, w); err != nil {
		fmt.Fprintf(w, "Could not open browser automatically: %v\n", err)
	}
	return nil
}

func stopDockerInstance(st *instance.State, w io.Writer) error {
	if st == nil || !st.Docker {
		return nil
	}
	if st.ComposeFile == "" {
		return nil
	}
	if _, err := os.Stat(st.ComposeFile); os.IsNotExist(err) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	args := []string{"compose"}
	if st.ComposeProject != "" {
		args = append(args, "-p", st.ComposeProject)
	}
	args = append(args, "-f", st.ComposeFile, "down")
	if out, err := runDockerCmd(ctx, os.Environ(), args...); err != nil {
		return fmt.Errorf("docker compose down: %w: %s", err, strings.TrimSpace(out))
	}
	return nil
}
