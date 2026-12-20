package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/localmodels"
	"github.com/LumabyteCo/aibutler/internal/vault"
)

// Step describes a single setup step.
type Step struct {
	Name      string `json:"name"`
	Completed bool   `json:"completed"`
}

// ModelStatus is a live, non-secret snapshot of the configured model for the
// onboarding wizard. It reports whether the model can answer right now (cloud
// key present, or local model installed in a reachable Ollama).
type ModelStatus struct {
	Provider        string `json:"provider"` // anthropic | openai | gemini | xai | local | ""
	Model           string `json:"model"`
	Ready           bool   `json:"ready"`
	Local           bool   `json:"local"`
	Detail          string `json:"detail"`
	OllamaURL       string `json:"ollama_url,omitempty"`
	OllamaReachable bool   `json:"ollama_reachable,omitempty"`
	EmbeddingModel  string `json:"embedding_model,omitempty"`
}

// CapabilityDefaults is the conservative capability summary shown in the
// onboarding wizard's final step. It reflects the effective config rather
// than a hard-coded promise.
type CapabilityDefaults struct {
	ActiveChannels       []string `json:"active_channels"`
	AutonomyLevel        string   `json:"autonomy_level"`
	ShellMode            string   `json:"shell_mode"`
	ShellAllowedCount    int      `json:"shell_allowlist_count"`
	SafetyControlEnabled bool     `json:"safety_control_enabled"`
}

// Wizard provides a first-run onboarding flow via HTTP API.
type Wizard struct {
	mu             sync.Mutex
	configPath     string
	config         *config.Config
	vault          vault.Vault
	completed      bool
	steps          map[string]bool
	modelProbe     func(context.Context) ModelStatus
	onModelUpdated func()
}

// New creates a setup wizard. Completion is restored from
// settings.onboarding_completed so a finished wizard stays closed across
// launches.
func New(configPath string, cfg *config.Config) *Wizard {
	if cfg == nil {
		cfg = config.Default()
	}
	return &Wizard{
		configPath: configPath,
		config:     cfg,
		completed:  cfg.Settings.OnboardingComplete,
		steps:      make(map[string]bool),
	}
}

// SetVault wires the credential vault used to store optional cloud API keys
// entered in the wizard. Must be called before serving requests.
func (w *Wizard) SetVault(v vault.Vault) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.vault = v
}

// SetOnModelUpdated registers a callback invoked after the model/provider is
// changed so the running process can reload its model adapter without a
// restart.
func (w *Wizard) SetOnModelUpdated(fn func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onModelUpdated = fn
}

// SetModelProbe overrides the model status probe (tests).
func (w *Wizard) SetModelProbe(fn func(context.Context) ModelStatus) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.modelProbe = fn
}

// IsComplete returns whether onboarding has been completed.
func (w *Wizard) IsComplete() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.completed
}

// Handler returns an http.Handler with all setup API routes.
func (w *Wizard) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/setup/status", w.handleStatus)
	mux.HandleFunc("/api/setup/model", w.handleModel)
	mux.HandleFunc("/api/setup/channels", w.handleChannels)
	mux.HandleFunc("/api/setup/complete", w.handleComplete)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (w *Wizard) handleStatus(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	w.mu.Lock()
	completed := w.completed
	stepModel := w.steps["model"]
	stepChannels := w.steps["channels"]
	probe := w.modelProbe
	cfg := w.config
	// Snapshot the config fields needed for status/defaults while holding the
	// lock; the network probe happens after unlocking.
	model := strings.TrimSpace(cfg.Configurations.Models.Primary)
	if model == "" {
		model = strings.TrimSpace(cfg.Settings.Model)
	}
	baseURL := strings.TrimSpace(cfg.Configurations.Models.BaseURL)
	embeddingModel := strings.TrimSpace(cfg.Configurations.Embedding.Model)
	channels := append([]string(nil), cfg.Settings.ActiveChannels...)
	autonomy := strings.TrimSpace(cfg.Options.Agents.AutonomyLevel)
	if autonomy == "" {
		autonomy = "l1"
	}
	shellMode := strings.TrimSpace(cfg.Configurations.Security.Shell.Mode)
	if shellMode == "" {
		shellMode = "allowlist"
	}
	shellAllowed := len(cfg.Configurations.Security.Shell.Allowed)
	safetyControl := cfg.Configurations.IoT.SafetyControlEnabled
	v := w.vault
	w.mu.Unlock()

	var status ModelStatus
	if probe != nil {
		status = probe(r.Context())
	} else {
		status = probeModelStatus(r.Context(), model, baseURL, embeddingModel, v)
	}

	steps := []Step{
		{Name: "model", Completed: stepModel || status.Ready},
		{Name: "channels", Completed: stepChannels || len(channels) > 0},
	}
	writeJSON(rw, http.StatusOK, map[string]interface{}{
		"completed": completed,
		"steps":     steps,
		"model":     status,
		"defaults": CapabilityDefaults{
			ActiveChannels:       channels,
			AutonomyLevel:        autonomy,
			ShellMode:            shellMode,
			ShellAllowedCount:    shellAllowed,
			SafetyControlEnabled: safetyControl,
		},
	})
}

func (w *Wizard) handleModel(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Limit request body to 1MB to prevent OOM from oversized payloads.
	r.Body = http.MaxBytesReader(rw, r.Body, 1024*1024)
	var body struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		APIKey   string `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(rw, http.StatusBadRequest, "invalid JSON")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	model := strings.TrimSpace(body.Model)
	apiKey := strings.TrimSpace(body.APIKey)

	w.mu.Lock()
	if w.completed {
		w.mu.Unlock()
		writeError(rw, http.StatusGone, "setup already completed")
		return
	}

	var vaultKey string
	switch provider {
	case "anthropic", "openai":
		if model == "" {
			if provider == "anthropic" {
				model = "claude-sonnet-4-6"
			} else {
				model = "gpt-4o"
			}
		}
		if (provider == "anthropic" && !strings.HasPrefix(model, "claude")) ||
			(provider == "openai" && !strings.HasPrefix(model, "gpt")) {
			w.mu.Unlock()
			writeError(rw, http.StatusBadRequest, "model does not match provider "+provider)
			return
		}
		vaultKey = provider + "_api_key"
		if apiKey == "" {
			if w.vault == nil || !vaultHas(w.vault, vaultKey) {
				w.mu.Unlock()
				writeError(rw, http.StatusBadRequest, "api_key is required for "+provider)
				return
			}
		}
	case "ollama", "local":
		if model == "" {
			model = w.config.Configurations.Models.Primary
		}
		if model == "" {
			w.mu.Unlock()
			writeError(rw, http.StatusBadRequest, "model is required for a local provider")
			return
		}
		if !strings.Contains(model, "/") {
			model = "ollama/" + model
		}
		provider = "local"
	case "skip", "":
		w.mu.Unlock()
		writeJSON(rw, http.StatusOK, map[string]string{"status": "skipped"})
		return
	default:
		w.mu.Unlock()
		writeError(rw, http.StatusBadRequest, "unsupported provider (use anthropic, openai, or local)")
		return
	}

	if vaultKey != "" && apiKey != "" {
		if w.vault == nil {
			w.mu.Unlock()
			writeError(rw, http.StatusServiceUnavailable, "credential vault is unavailable — add the key with `aibutler vault set "+vaultKey+" <key>`")
			return
		}
		if err := w.vault.Store(r.Context(), vault.Credential{
			Key:   vaultKey,
			Type:  vault.CredAPIKey,
			Value: []byte(apiKey),
		}); err != nil {
			w.mu.Unlock()
			writeError(rw, http.StatusInternalServerError, "could not store API key in the credential vault")
			return
		}
	}

	w.config.Configurations.Models.Primary = model
	w.config.Settings.Model = model
	w.steps["model"] = true
	if w.configPath != "" {
		if err := w.writeConfigLocked(); err != nil {
			w.mu.Unlock()
			writeError(rw, http.StatusInternalServerError, fmt.Sprintf("write config: %v", err))
			return
		}
	}
	cb := w.onModelUpdated
	w.mu.Unlock()

	if cb != nil {
		cb()
	}
	writeJSON(rw, http.StatusOK, map[string]string{
		"status":   "configured",
		"provider": provider,
		"model":    model,
	})
}

func (w *Wizard) handleChannels(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Limit request body to 1MB to prevent OOM from oversized payloads.
	r.Body = http.MaxBytesReader(rw, r.Body, 1024*1024)
	var body struct {
		ActiveChannels []string `json:"active_channels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(rw, http.StatusBadRequest, "invalid JSON")
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.completed {
		writeError(rw, http.StatusGone, "setup already completed")
		return
	}

	if len(body.ActiveChannels) > 0 {
		w.config.Settings.ActiveChannels = body.ActiveChannels
	}
	w.steps["channels"] = true

	writeJSON(rw, http.StatusOK, map[string]string{"status": "configured"})
}

func (w *Wizard) handleComplete(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.completed {
		writeError(rw, http.StatusGone, "setup already completed")
		return
	}

	w.applyConservativeDefaultsLocked()
	w.config.Settings.OnboardingComplete = true

	// Write config to disk.
	if w.configPath != "" {
		if err := w.writeConfigLocked(); err != nil {
			writeError(rw, http.StatusInternalServerError, fmt.Sprintf("write config: %v", err))
			return
		}
	}

	w.completed = true
	writeJSON(rw, http.StatusOK, map[string]string{"status": "complete"})
}

// applyConservativeDefaultsLocked fills only empty settings with the safe
// defaults. It never overrides values a user already configured (for example
// extra channels or a stricter/looser shell allowlist). Caller holds w.mu.
func (w *Wizard) applyConservativeDefaultsLocked() {
	cfg := w.config
	if len(cfg.Settings.ActiveChannels) == 0 {
		cfg.Settings.ActiveChannels = []string{"webchat"}
	}
	if strings.TrimSpace(cfg.Settings.AgentMode) == "" {
		cfg.Settings.AgentMode = "auto"
	}
	if strings.TrimSpace(cfg.Options.Agents.AutonomyLevel) == "" {
		// L1 is the conservative default: one turn at a time, every tool
		// still gated by the capability engine.
		cfg.Options.Agents.AutonomyLevel = "l1"
	}
	if strings.TrimSpace(cfg.Configurations.Security.Shell.Mode) == "" {
		cfg.Configurations.Security.Shell.Mode = "allowlist"
	}
}

// writeConfigLocked writes the current config to the config path as YAML
// (0600, atomic temp-file + rename). Caller must hold w.mu.
func (w *Wizard) writeConfigLocked() error {
	data, err := yaml.Marshal(w.config)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	dir := filepath.Dir(w.configPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod config: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close config: %w", err)
	}
	if err := os.Rename(tmpName, w.configPath); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	cleanup = false
	return nil
}

func vaultHas(v vault.Vault, key string) bool {
	if v == nil {
		return false
	}
	cred, err := v.Get(context.Background(), key)
	return err == nil && len(cred.Value) > 0
}

func cloudProviderForModel(model string) string {
	switch {
	case strings.HasPrefix(model, "claude"):
		return "anthropic"
	case strings.HasPrefix(model, "gpt"):
		return "openai"
	case strings.HasPrefix(model, "gemini"):
		return "gemini"
	case strings.HasPrefix(model, "grok"):
		return "xai"
	}
	return ""
}

func stripLocalModelPrefix(model string) string {
	for _, prefix := range []string{"ollama/", "lmstudio/", "vllm/", "localai/", "groq/", "deepseek/", "openai_compat/", "local/"} {
		if strings.HasPrefix(model, prefix) {
			return strings.TrimPrefix(model, prefix)
		}
	}
	return model
}

func probeModelStatus(ctx context.Context, model, baseURL, embeddingModel string, v vault.Vault) ModelStatus {
	model = strings.TrimSpace(model)
	embeddingModel = strings.TrimSpace(embeddingModel)
	provider := cloudProviderForModel(model)
	if provider != "" {
		keyName := provider + "_api_key"
		if vaultHas(v, keyName) {
			detail := fmt.Sprintf("%s is configured via %s — your API key is stored in the vault.", model, providerDisplay(provider))
			return ModelStatus{Provider: provider, Model: model, Ready: true, Detail: detail, EmbeddingModel: embeddingModel}
		}
		return ModelStatus{
			Provider:       provider,
			Model:          model,
			Ready:          false,
			Detail:         fmt.Sprintf("Add a%s %s API key below to use %s, or run `aibutler up` for a free local model.", articleFor(provider), providerDisplay(provider), model),
			EmbeddingModel: embeddingModel,
		}
	}
	if model == "" {
		return ModelStatus{Ready: false, Detail: "No model is configured yet. Add a cloud API key below or run `aibutler up` for a free local model.", EmbeddingModel: embeddingModel}
	}

	// Local/OpenAI-compatible model: probe Ollama's /api/tags.
	base := localmodels.NormalizeBaseURL(baseURL)
	bare := stripLocalModelPrefix(model)
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	client := localmodels.NewClient(base)
	client.HTTP = &http.Client{Timeout: 2 * time.Second}
	tags, err := client.Tags(probeCtx)
	if err != nil {
		return ModelStatus{
			Provider:        "local",
			Model:           model,
			Ready:           false,
			Local:           true,
			Detail:          fmt.Sprintf("Local model %s is not ready — Ollama isn't reachable at %s. Start Ollama or run `aibutler up`.", bare, base),
			OllamaURL:       base,
			OllamaReachable: false,
			EmbeddingModel:  embeddingModel,
		}
	}
	for _, tag := range tags {
		if localmodels.MatchName(tag.Name, bare) || (tag.Model != "" && localmodels.MatchName(tag.Model, bare)) {
			return ModelStatus{
				Provider:        "local",
				Model:           model,
				Ready:           true,
				Local:           true,
				Detail:          fmt.Sprintf("%s is ready on Ollama at %s — free and on-device.", bare, base),
				OllamaURL:       base,
				OllamaReachable: true,
				EmbeddingModel:  embeddingModel,
			}
		}
	}
	return ModelStatus{
		Provider:        "local",
		Model:           model,
		Ready:           false,
		Local:           true,
		Detail:          fmt.Sprintf("Ollama is reachable at %s, but %s isn't installed yet. Run `aibutler up` or `ollama pull %s`.", base, bare, bare),
		OllamaURL:       base,
		OllamaReachable: true,
		EmbeddingModel:  embeddingModel,
	}
}

func providerDisplay(provider string) string {
	switch provider {
	case "anthropic":
		return "Anthropic Claude"
	case "openai":
		return "OpenAI"
	case "gemini":
		return "Google Gemini"
	case "xai":
		return "xAI Grok"
	default:
		return provider
	}
}

func articleFor(provider string) string {
	switch provider {
	case "anthropic", "openai", "xai":
		return "n"
	default:
		return ""
	}
}
