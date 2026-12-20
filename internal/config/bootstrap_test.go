package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/config"
)

func TestWriteInitialLocalConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := config.WriteInitialLocalConfig(path, "qwen3.5:2b-q8_0", "http://127.0.0.1:11500/", "nomic-embed-text:v1.5"); err != nil {
		t.Fatalf("WriteInitialLocalConfig: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0600 {
		t.Errorf("config mode = %04o, want 0600", perm)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config.Validate: %v", err)
	}
	if cfg.Settings.Model != "ollama/qwen3.5:2b-q8_0" {
		t.Errorf("model = %q", cfg.Settings.Model)
	}
	if cfg.Settings.AgentMode != "auto" {
		t.Errorf("agent_mode = %q", cfg.Settings.AgentMode)
	}
	if len(cfg.Settings.ActiveChannels) != 1 || cfg.Settings.ActiveChannels[0] != "webchat" {
		t.Errorf("active_channels = %v", cfg.Settings.ActiveChannels)
	}
	if cfg.Configurations.Models.BaseURL != "http://127.0.0.1:11500" {
		t.Errorf("models.base_url = %q", cfg.Configurations.Models.BaseURL)
	}
	if cfg.Configurations.Embedding.Provider != "ollama" || cfg.Configurations.Embedding.Model != "nomic-embed-text:v1.5" || cfg.Configurations.Embedding.BaseURL != "http://127.0.0.1:11500" {
		t.Errorf("embedding config = %+v", cfg.Configurations.Embedding)
	}

	// Must not overwrite an existing config.
	if err := config.WriteInitialLocalConfig(path, "llama3.2:3b", "", "nomic-embed-text:v1.5"); !errors.Is(err, os.ErrExist) {
		t.Errorf("second WriteInitialLocalConfig err = %v, want os.ErrExist", err)
	}
}

func TestWriteInitialLocalConfigWithoutEmbedding(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := config.WriteInitialLocalConfig(path, "llama3.2:3b", "http://127.0.0.1:11434", ""); err != nil {
		t.Fatalf("WriteInitialLocalConfig: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Configurations.Embedding.Provider != "" || cfg.Configurations.Embedding.Model != "" {
		t.Errorf("embedding should be omitted when empty: %+v", cfg.Configurations.Embedding)
	}
}
