package setup_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/vault"
	"github.com/LumabyteCo/aibutler/internal/webchat/setup"
)

type fakeVault struct {
	mu    sync.Mutex
	creds map[string]vault.Credential
}

func newFakeVault() *fakeVault { return &fakeVault{creds: map[string]vault.Credential{}} }

func (f *fakeVault) Store(_ context.Context, c vault.Credential) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creds[c.Key] = c
	return nil
}
func (f *fakeVault) Get(_ context.Context, key string) (vault.Credential, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.creds[key]
	if !ok {
		return vault.Credential{}, vault.ErrNotFound
	}
	return c, nil
}
func (f *fakeVault) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.creds, key)
	return nil
}
func (f *fakeVault) List(_ context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.creds))
	for k := range f.creds {
		out = append(out, k)
	}
	return out, nil
}
func (f *fakeVault) Has(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.creds[key]
	return ok, nil
}
func (f *fakeVault) HealthCheck(_ context.Context) error { return nil }

func TestStatusEndpoint(t *testing.T) {
	cfg := config.Default()
	w := setup.New("", cfg)
	handler := w.Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/setup/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if resp["completed"].(bool) {
		t.Error("expected completed = false")
	}
	steps := resp["steps"].([]interface{})
	if len(steps) != 2 {
		t.Errorf("steps count = %d, want 2", len(steps))
	}
	model := resp["model"].(map[string]interface{})
	if model["provider"] != "anthropic" {
		t.Errorf("model provider = %v, want anthropic (config default)", model["provider"])
	}
	if model["ready"].(bool) {
		t.Error("fresh default model without an API key must not be ready")
	}
	defaults := resp["defaults"].(map[string]interface{})
	if defaults["autonomy_level"] != "l1" || defaults["shell_mode"] != "allowlist" {
		t.Errorf("defaults = %+v", defaults)
	}
	if got := defaults["active_channels"].([]interface{}); len(got) != 1 || got[0] != "webchat" {
		t.Errorf("active_channels = %v, want [webchat]", got)
	}
	if defaults["safety_control_enabled"].(bool) {
		t.Error("safety_control_enabled should be false by default")
	}
}

func TestModelConfigStoresKeyInVaultAndUpdatesConfig(t *testing.T) {
	cfg := config.Default()
	v := newFakeVault()
	w := setup.New("", cfg)
	w.SetVault(v)
	handler := w.Handler()

	body := `{"provider":"anthropic","model":"claude-sonnet-4-6","api_key":"sk-ant-secret-test-key"}`
	req := httptest.NewRequest(http.MethodPost, "/api/setup/model", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if cfg.Configurations.Models.Primary != "claude-sonnet-4-6" {
		t.Errorf("model = %q, want 'claude-sonnet-4-6'", cfg.Configurations.Models.Primary)
	}
	if cfg.Settings.Model != "claude-sonnet-4-6" {
		t.Errorf("settings.model = %q", cfg.Settings.Model)
	}
	cred, err := v.Get(context.Background(), "anthropic_api_key")
	if err != nil {
		t.Fatalf("key not stored in vault: %v", err)
	}
	if string(cred.Value) != "sk-ant-secret-test-key" {
		t.Errorf("vault value = %q", cred.Value)
	}
	if strings.Contains(rec.Body.String(), "sk-ant-secret-test-key") {
		t.Error("response must never echo the API key")
	}
	// Status should now show the cloud provider ready.
	req = httptest.NewRequest(http.MethodGet, "/api/setup/status", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var status struct {
		Model setup.ModelStatus `json:"model"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if !status.Model.Ready || status.Model.Provider != "anthropic" {
		t.Errorf("model status = %+v, want ready anthropic", status.Model)
	}
}

func TestModelConfigRequiresKeyAndVault(t *testing.T) {
	cfg := config.Default()
	w := setup.New("", cfg)
	req := httptest.NewRequest(http.MethodPost, "/api/setup/model",
		bytes.NewBufferString(`{"provider":"openai","api_key":"sk-test"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing vault status = %d, want 503", rec.Code)
	}

	w.SetVault(newFakeVault())
	req = httptest.NewRequest(http.MethodPost, "/api/setup/model",
		bytes.NewBufferString(`{"provider":"openai"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing key status = %d, want 400", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/setup/model",
		bytes.NewBufferString(`{"provider":"mystery","api_key":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider status = %d, want 400", rec.Code)
	}
}

func TestModelConfigSkipAndCallback(t *testing.T) {
	cfg := config.Default()
	w := setup.New("", cfg)
	callbackCalls := 0
	w.SetOnModelUpdated(func() { callbackCalls++ })

	req := httptest.NewRequest(http.MethodPost, "/api/setup/model",
		bytes.NewBufferString(`{"provider":"skip"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || callbackCalls != 0 {
		t.Fatalf("skip status=%d callbacks=%d", rec.Code, callbackCalls)
	}

	w.SetVault(newFakeVault())
	req = httptest.NewRequest(http.MethodPost, "/api/setup/model",
		bytes.NewBufferString(`{"provider":"openai","api_key":"sk-test"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("openai status = %d body=%s", rec.Code, rec.Body.String())
	}
	if cfg.Settings.Model != "gpt-4o" {
		t.Errorf("default openai model = %q, want gpt-4o", cfg.Settings.Model)
	}
	if callbackCalls != 1 {
		t.Errorf("callback calls = %d, want 1", callbackCalls)
	}
}

func TestChannelsConfig(t *testing.T) {
	cfg := config.Default()
	w := setup.New("", cfg)
	handler := w.Handler()

	body := `{"active_channels":["webchat","telegram"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/setup/channels", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	if len(cfg.Settings.ActiveChannels) != 2 {
		t.Errorf("active channels = %d, want 2", len(cfg.Settings.ActiveChannels))
	}
}

func TestCompleteEndpointPersistsOnboardingAndClosesWizard(t *testing.T) {
	cfg := config.Default()
	cfg.Settings.ActiveChannels = nil // exercise conservative default
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	w := setup.New(configPath, cfg)
	handler := w.Handler()

	// Complete setup.
	req := httptest.NewRequest(http.MethodPost, "/api/setup/complete", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if !w.IsComplete() {
		t.Error("expected IsComplete() = true after /api/setup/complete")
	}

	fi, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("expected config file to be written: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0600 {
		t.Errorf("config mode = %04o, want 0600", perm)
	}
	loaded, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("load written config: %v", err)
	}
	if !loaded.Settings.OnboardingComplete {
		t.Error("onboarding_completed was not persisted")
	}
	if len(loaded.Settings.ActiveChannels) != 1 || loaded.Settings.ActiveChannels[0] != "webchat" {
		t.Errorf("active_channels = %v, want [webchat]", loaded.Settings.ActiveChannels)
	}
	if loaded.Options.Agents.AutonomyLevel != "l1" {
		t.Errorf("autonomy_level = %q, want l1", loaded.Options.Agents.AutonomyLevel)
	}
	if loaded.Configurations.Security.Shell.Mode != "allowlist" {
		t.Errorf("shell mode = %q, want allowlist", loaded.Configurations.Security.Shell.Mode)
	}

	// Mutations are closed after completion.
	req = httptest.NewRequest(http.MethodPost, "/api/setup/model", bytes.NewBufferString(`{"provider":"anthropic"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusGone {
		t.Fatalf("post-complete model status = %d, want 410", rec.Code)
	}

	// A fresh wizard from the persisted config starts closed.
	reloaded, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	w2 := setup.New(configPath, reloaded)
	if !w2.IsComplete() {
		t.Error("reloaded wizard should be complete")
	}
	req = httptest.NewRequest(http.MethodPost, "/api/setup/complete", nil)
	rec = httptest.NewRecorder()
	w2.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusGone {
		t.Errorf("reloaded complete status = %d, want 410", rec.Code)
	}
}

func TestStatusProbesLocalOllamaModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{
			{"name": "qwen3.5:2b-q8_0", "model": "qwen3.5:2b-q8_0", "digest": "abc"},
		}})
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Settings.Model = "ollama/qwen3.5:2b-q8_0"
	cfg.Configurations.Models.Primary = "ollama/qwen3.5:2b-q8_0"
	cfg.Configurations.Models.BaseURL = srv.URL
	cfg.Configurations.Embedding.Model = "nomic-embed-text:v1.5"

	rec := httptest.NewRecorder()
	setup.New("", cfg).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/setup/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var status struct {
		Model setup.ModelStatus `json:"model"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if !status.Model.Ready || !status.Model.Local || !status.Model.OllamaReachable {
		t.Errorf("model status = %+v, want ready local reachable", status.Model)
	}
	if status.Model.EmbeddingModel != "nomic-embed-text:v1.5" {
		t.Errorf("embedding = %q", status.Model.EmbeddingModel)
	}

	// Reachable Ollama but model not installed yet.
	cfg.Configurations.Models.Primary = "ollama/llama3.2:3b"
	cfg.Settings.Model = "ollama/llama3.2:3b"
	rec = httptest.NewRecorder()
	setup.New("", cfg).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/setup/status", nil))
	status.Model = setup.ModelStatus{}
	if err := json.NewDecoder(rec.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if status.Model.Ready || !status.Model.OllamaReachable {
		t.Errorf("missing-model status = %+v, want not ready but reachable", status.Model)
	}

	// Unreachable endpoint reports not ready.
	srv.Close()
	cfg.Configurations.Models.BaseURL = srv.URL
	rec = httptest.NewRecorder()
	setup.New("", cfg).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/setup/status", nil))
	status.Model = setup.ModelStatus{}
	if err := json.NewDecoder(rec.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if status.Model.Ready || status.Model.OllamaReachable {
		t.Errorf("unreachable status = %+v, want not ready/unreachable", status.Model)
	}
}
