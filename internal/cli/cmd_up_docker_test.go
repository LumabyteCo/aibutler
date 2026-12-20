package cli

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/instance"
	"github.com/LumabyteCo/aibutler/internal/vault"
)

func TestDockerComposeBundleContents(t *testing.T) {
	doc := dockerComposeYAML()
	for _, want := range []string{
		"image: ${AIBUTLER_DOCKER_IMAGE:-ghcr.io/lumabyteco/aibutler:latest}",
		`"127.0.0.1:${AIBUTLER_PORT:-3377}:3377"`,
		"AIBUTLER_DATA: /data",
		`AIBUTLER_WEB_BIND: "0.0.0.0"`,
		`AIBUTLER_LOCAL_AUTH: "1"`,
		`AIBUTLER_LOOPBACK_HOSTS_ONLY: "1"`,
		"AIBUTLER_HANDOFF_TOKEN: ${AIBUTLER_HANDOFF_TOKEN:-}",
		"AIBUTLER_VAULT_PASSPHRASE: ${AIBUTLER_VAULT_PASSPHRASE:-}",
		"aibutler-data:/data",
		"restart: unless-stopped",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("compose bundle missing %q:\n%s", want, doc)
		}
	}
}

func TestDockerImageAndProjectName(t *testing.T) {
	t.Setenv("AIBUTLER_DOCKER_IMAGE", "")
	if got := dockerImageForVersion("0.9.0"); got != "ghcr.io/lumabyteco/aibutler:0.9.0" {
		t.Errorf("image = %q", got)
	}
	if got := dockerImageForVersion("v0.9.0"); got != "ghcr.io/lumabyteco/aibutler:0.9.0" {
		t.Errorf("image = %q", got)
	}
	if got := dockerImageForVersion("0.0.0-dev"); got != "ghcr.io/lumabyteco/aibutler:latest" {
		t.Errorf("dev image = %q", got)
	}
	t.Setenv("AIBUTLER_DOCKER_IMAGE", "example.local/custom:tag")
	if got := dockerImageForVersion("0.9.0"); got != "example.local/custom:tag" {
		t.Errorf("override image = %q", got)
	}
	a := dockerProjectName("/tmp/aibutler-one")
	b := dockerProjectName("/tmp/aibutler-two")
	if !strings.HasPrefix(a, "aibutler-") || len(a) != len("aibutler-")+8 {
		t.Errorf("project name = %q", a)
	}
	if a == b {
		t.Error("different data dirs should get different compose projects")
	}
	if a != dockerProjectName("/tmp/aibutler-one") {
		t.Error("project name should be stable")
	}
}

func TestCmdUpDockerRequiresDockerCompose(t *testing.T) {
	old := runDockerCmd
	runDockerCmd = func(context.Context, []string, ...string) (string, error) {
		return "docker: not found", fmt.Errorf("exec: docker not found")
	}
	t.Cleanup(func() { runDockerCmd = old })
	err := cmdUpDocker(t.TempDir(), upOptions{autoPort: true, noOpen: true}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "Docker with Compose v2 is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestCmdUpDockerLifecycleAndStop(t *testing.T) {
	old := runDockerCmd
	t.Cleanup(func() { runDockerCmd = old })

	var mu sync.Mutex
	var instanceID string
	var srv *httptest.Server
	var calls [][]string
	var lastEnv map[string]string
	// Reserve a free port, then let the fake `compose up` bind the health
	// server on it after pickDockerPort has released its probe listener.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	runDockerCmd = func(_ context.Context, env []string, args ...string) (string, error) {
		mu.Lock()
		calls = append(calls, append([]string{}, args...))
		mu.Unlock()
		envMap := map[string]string{}
		for _, kv := range env {
			if i := strings.IndexByte(kv, '='); i > 0 {
				envMap[kv[:i]] = kv[i+1:]
			}
		}
		joined := strings.Join(args, " ")
		if joined == "compose version" {
			return "Docker Compose version v2.30.0", nil
		}
		if strings.Contains(joined, " up -d") {
			mu.Lock()
			lastEnv = envMap
			instanceID = envMap["AIBUTLER_INSTANCE_ID"]
			mu.Unlock()
			srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				id := instanceID
				mu.Unlock()
				w.Header().Set(instance.InstanceHeader, id)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"status":"healthy"}`))
			}))
			serverLn, lerr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if lerr != nil {
				return "", lerr
			}
			srv.Listener = serverLn
			srv.Start()
			return "started", nil
		}
		if strings.Contains(joined, " down") {
			return "stopped", nil
		}
		return "", nil
	}
	t.Cleanup(func() {
		if srv != nil {
			srv.Close()
		}
	})

	dataDir := t.TempDir()
	var out bytes.Buffer
	if err := cmdUpDocker(dataDir, upOptions{port: port, noOpen: true}, &out); err != nil {
		t.Fatalf("cmdUpDocker: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "AI Butler is running in Docker") || !strings.Contains(out.String(), "/auth/handoff?code=") {
		t.Errorf("output = %s", out.String())
	}
	mu.Lock()
	env := lastEnv
	callsCopy := append([][]string{}, calls...)
	mu.Unlock()
	for _, key := range []string{
		"AIBUTLER_DOCKER_IMAGE",
		"AIBUTLER_PORT",
		"AIBUTLER_INSTANCE_ID",
		"AIBUTLER_HANDOFF_TOKEN",
		"AIBUTLER_VAULT_PASSPHRASE",
	} {
		if env[key] == "" {
			t.Errorf("compose env missing %s: %+v", key, env)
		}
	}
	if env["AIBUTLER_PORT"] != fmt.Sprintf("%d", port) {
		t.Errorf("compose port env = %q, want %d", env["AIBUTLER_PORT"], port)
	}
	// Secrets must not be embedded in the compose file.
	composePath := filepath.Join(dataDir, "docker", "docker-compose.yml")
	composeBytes, err := os.ReadFile(composePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(composeBytes), env["AIBUTLER_HANDOFF_TOKEN"]) || strings.Contains(string(composeBytes), env["AIBUTLER_VAULT_PASSPHRASE"]) {
		t.Error("compose file must not contain per-run secrets")
	}
	if fi, _ := os.Stat(composePath); fi.Mode().Perm() != 0600 {
		t.Errorf("compose mode = %04o, want 0600", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Join(dataDir, "docker", "vault.passphrase")); fi.Mode().Perm() != 0600 {
		t.Errorf("passphrase mode = %04o, want 0600", fi.Mode().Perm())
	}

	st, err := instance.ReadState(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Docker || st.ComposeProject == "" || st.ComposeFile != composePath || st.HandoffToken == "" || st.Port != port {
		t.Errorf("state = %+v", st)
	}

	var stopOut bytes.Buffer
	if err := CmdStop(dataDir, nil, &stopOut); err != nil {
		t.Fatalf("CmdStop: %v", err)
	}
	if !strings.Contains(stopOut.String(), "AI Butler (Docker) stopped") {
		t.Errorf("stop output = %s", stopOut.String())
	}
	if _, err := os.Stat(instance.StatePath(dataDir)); !os.IsNotExist(err) {
		t.Error("state file still exists after Docker stop")
	}
	foundDown := false
	for _, c := range callsCopy {
		if strings.Contains(strings.Join(c, " "), "compose") && strings.Contains(strings.Join(c, " "), "down") {
			foundDown = true
		}
	}
	// The down call happens during CmdStop, after callsCopy was captured.
	mu.Lock()
	for _, c := range calls {
		if strings.Contains(strings.Join(c, " "), "compose") && strings.Contains(strings.Join(c, " "), "down") {
			foundDown = true
		}
	}
	mu.Unlock()
	if !foundDown {
		t.Errorf("docker compose down was not called: %v", calls)
	}
}

func TestBootstrapEnvOverridesForContainers(t *testing.T) {
	t.Setenv("AIBUTLER_WEB_BIND", "0.0.0.0")
	t.Setenv("AIBUTLER_WEB_PORT", "3456")
	t.Setenv("AIBUTLER_LOCAL_AUTH", "1")
	t.Setenv("AIBUTLER_VAULT_PASSPHRASE", "test-container-passphrase")
	dataDir := t.TempDir()
	app, err := Bootstrap(dataDir, ":memory:")
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	t.Cleanup(app.Shutdown)
	if app.Config.Configurations.Web.BindAddress != "0.0.0.0" {
		t.Errorf("bind = %q, want 0.0.0.0", app.Config.Configurations.Web.BindAddress)
	}
	if app.Config.Configurations.Web.Port != 3456 {
		t.Errorf("port = %d, want 3456", app.Config.Configurations.Web.Port)
	}
	if app.handoffToken == "" {
		t.Error("handoff token should be generated")
	}
	ctx := context.Background()
	cred := vault.Credential{Key: "container_test_key", Value: []byte("value")}
	if err := app.Vault.Store(ctx, cred); err != nil {
		t.Fatalf("store in passphrase vault: %v", err)
	}
	got, err := app.Vault.Get(ctx, "container_test_key")
	if err != nil || string(got.Value) != "value" {
		t.Fatalf("get from passphrase vault = %q, %v", got.Value, err)
	}
	entries, err := os.ReadDir(filepath.Join(dataDir, "vault"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected encrypted file vault under %s/vault: entries=%v err=%v", dataDir, entries, err)
	}
}
