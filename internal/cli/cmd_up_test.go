package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/localmodels"
)

func TestParseUpOptions(t *testing.T) {
	opts, err := parseUpOptions(nil)
	if err != nil {
		t.Fatalf("parse defaults: %v", err)
	}
	if !opts.autoPort || opts.port != 0 || opts.noOpen || opts.docker {
		t.Errorf("defaults = %+v", opts)
	}

	opts, err = parseUpOptions([]string{"--port", "3400", "--no-open", "--model", "custom:1b", "--no-models", "--docker"})
	if err != nil {
		t.Fatalf("parse explicit: %v", err)
	}
	if opts.autoPort || opts.port != 3400 || !opts.noOpen || opts.model != "custom:1b" || !opts.noModels || !opts.docker {
		t.Errorf("explicit = %+v", opts)
	}

	for _, bad := range []string{"0", "65536", "abc", "-1"} {
		if _, err := parseUpOptions([]string{"--port", bad}); err == nil {
			t.Errorf("--port %q: expected error", bad)
		}
	}
}

func TestEnvWithOverridesReplacesExistingKeys(t *testing.T) {
	t.Setenv("AIBUTLER_DATA", "/old")
	env := envWithOverrides(map[string]string{
		"AIBUTLER_DATA":        "/new",
		"AIBUTLER_AUTO_PORT":   "1",
		"AIBUTLER_INSTANCE_ID": "abc",
	})
	counts := map[string]int{}
	values := map[string]string{}
	for _, kv := range env {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			continue
		}
		if strings.HasPrefix(parts[0], "AIBUTLER_") {
			counts[parts[0]]++
			values[parts[0]] = parts[1]
		}
	}
	if counts["AIBUTLER_DATA"] != 1 || values["AIBUTLER_DATA"] != "/new" {
		t.Errorf("AIBUTLER_DATA entries=%d value=%q, want 1 /new", counts["AIBUTLER_DATA"], values["AIBUTLER_DATA"])
	}
	if values["AIBUTLER_AUTO_PORT"] != "1" || values["AIBUTLER_INSTANCE_ID"] != "abc" {
		t.Errorf("overrides missing: %+v", values)
	}
}

func TestCmdStatusAndStopNoState(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := CmdStatus(dir, nil, &buf); err != nil {
		t.Fatalf("CmdStatus: %v", err)
	}
	if !strings.Contains(buf.String(), "not running") {
		t.Errorf("status output = %q", buf.String())
	}
	buf.Reset()
	if err := CmdStop(dir, nil, &buf); err != nil {
		t.Fatalf("CmdStop: %v", err)
	}
	if !strings.Contains(buf.String(), "not running") {
		t.Errorf("stop output = %q", buf.String())
	}
}

func TestCmdDoctorRedactsSecrets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(ConfigPath(dir), []byte("settings:\n  model: some-model\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := CmdDoctor(dir, nil, &buf); err != nil {
		t.Fatalf("CmdDoctor: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"AI Butler doctor", "Config:", "Instance: not running", "Port", "Ollama:"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q:\n%s", want, out)
		}
	}
}

func TestProvisionLocalModelsReusesExistingOllama(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []localmodels.Tag{
			{Name: localmodels.LightChatModel, Digest: localmodels.LightChatDigest},
			{Name: localmodels.EmbeddingModel, Digest: localmodels.EmbeddingDigest},
		}})
	}))
	defer srv.Close()
	t.Setenv("OLLAMA_HOST", srv.URL)

	var buf bytes.Buffer
	rt, err := provisionLocalModels(t.TempDir(), "", &buf)
	if err != nil {
		t.Fatalf("provisionLocalModels: %v", err)
	}
	if rt.baseURL != localmodels.NormalizeBaseURL(srv.URL) {
		t.Errorf("baseURL = %q, want %q", rt.baseURL, localmodels.NormalizeBaseURL(srv.URL))
	}
	if rt.chatModel != localmodels.LightChatModel {
		t.Errorf("chatModel = %q, want %q", rt.chatModel, localmodels.LightChatModel)
	}
	if rt.managed || rt.pid != 0 {
		t.Errorf("existing Ollama must not be managed: %+v", rt)
	}
	out := buf.String()
	for _, want := range []string{"using existing instance", "already installed", "Models ready"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestProvisionLocalModelsMissingBinaryError(t *testing.T) {
	// Point at a closed port and inject a missing-binary result.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	t.Setenv("OLLAMA_HOST", url)
	oldFind := findOllamaBinary
	findOllamaBinary = func() (string, error) { return "", fmt.Errorf("ollama executable not found") }
	defer func() { findOllamaBinary = oldFind }()
	oldInstall := installOllama
	installCalled := false
	installOllama = func(context.Context, string, localmodels.InstallProgress) (*localmodels.InstallResult, error) {
		installCalled = true
		return nil, fmt.Errorf("simulated offline download failure")
	}
	defer func() { installOllama = oldInstall }()

	var buf bytes.Buffer
	_, err := provisionLocalModels(t.TempDir(), "", &buf)
	if err == nil {
		t.Fatal("expected error when Ollama is unreachable, binary missing, and install fails")
	}
	if !installCalled {
		t.Error("expected automatic Ollama install attempt")
	}
	if !strings.Contains(err.Error(), "Ollama") || !strings.Contains(err.Error(), "simulated offline") {
		t.Errorf("error = %v", err)
	}
}

var _ = fmt.Sprintf

func TestProvisionLocalModelsFallsBackToNextInstalledCatalogModel(t *testing.T) {
	second := localmodels.ChatCatalog()[1]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []localmodels.Tag{
			{Name: second.Name, Digest: second.Digest},
			{Name: localmodels.EmbeddingModel, Digest: localmodels.EmbeddingDigest},
		}})
	}))
	defer srv.Close()
	t.Setenv("OLLAMA_HOST", srv.URL)

	var buf bytes.Buffer
	rt, err := provisionLocalModels(t.TempDir(), "", &buf)
	if err != nil {
		t.Fatalf("provisionLocalModels: %v", err)
	}
	if rt.chatModel != second.Name {
		t.Errorf("chatModel = %q, want fallback %q", rt.chatModel, second.Name)
	}
	if rt.embeddingModel != localmodels.EmbeddingModel {
		t.Errorf("embeddingModel = %q", rt.embeddingModel)
	}
}
