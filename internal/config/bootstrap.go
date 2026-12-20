package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// WriteInitialLocalConfig creates a minimal config.yaml for a fresh `aibutler
// up` run using a local Ollama model and the local embedding model. It
// refuses to overwrite an existing config (O_CREATE|O_EXCL), so user edits
// are never clobbered.
func WriteInitialLocalConfig(path, chatModel, ollamaBaseURL, embeddingModel string) error {
	chatModel = strings.TrimSpace(chatModel)
	if chatModel == "" {
		return fmt.Errorf("config: chat model is required")
	}
	modelRef := chatModel
	if !strings.HasPrefix(modelRef, "ollama/") {
		modelRef = "ollama/" + modelRef
	}
	base := strings.TrimRight(strings.TrimSpace(ollamaBaseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:11434"
	}

	configurations := map[string]any{
		"web": map[string]any{
			"port":         3377,
			"bind_address": "localhost",
		},
		"models": map[string]any{
			"primary":  modelRef,
			"base_url": base,
		},
	}
	if embeddingModel = strings.TrimSpace(embeddingModel); embeddingModel != "" {
		configurations["embedding"] = map[string]any{
			"provider": "ollama",
			"model":    embeddingModel,
			"base_url": base,
		}
	}
	doc := map[string]any{
		"settings": map[string]any{
			"persona_name":    "Butler",
			"language":        "en",
			"timezone":        "UTC",
			"model":           modelRef,
			"agent_mode":      "auto",
			"active_channels": []string{"webchat"},
		},
		"configurations": configurations,
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("config: marshal initial config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("config: mkdir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("config: create %s: %w", path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("config: close %s: %w", path, err)
	}
	return nil
}
