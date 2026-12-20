package localmodels

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// EmbeddingModel is the local embedding model used for memory vectors.
	EmbeddingModel = "nomic-embed-text:v1.5"
	// EmbeddingDigest pins the reviewed Ollama registry digest for EmbeddingModel.
	EmbeddingDigest = "0a109f422b47e3a30ba2b10eca18548e944e8a23073ee3f3e947efcf3c45e59f"

	// LightChatModel is the default small chat model for 8 GB machines.
	LightChatModel = "llama3.2:3b"
	// LightChatDigest pins the reviewed Ollama registry digest for LightChatModel.
	LightChatDigest = "a80c4f17acd55265feec403c7aef86be0c25983ab279d83f3bcd3abbcb5b8b72"
)

// Spec describes a model that should be installed. An empty Digest skips
// pin verification (used for user-requested custom models).
type Spec struct {
	Name   string
	Digest string
	Role   string
}

// Event is a provisioning progress update.
type Event struct {
	Model     string
	Status    string
	Completed int64
	Total     int64
	Digest    string
	Present   bool
}

// Resolved is a model verified present after Ensure.
type Resolved struct {
	Name   string
	Digest string
	Role   string
}

// DefaultSpecs returns the default local model set: the requested chat model
// (or LightChatModel) plus the embedding model. Known models carry pinned
// registry digests; custom models are verified by presence only.
func DefaultSpecs(chatModel string) []Spec {
	chatModel = strings.TrimSpace(chatModel)
	if chatModel == "" {
		chatModel = LightChatModel
	}
	chat := Spec{Name: chatModel, Role: "chat"}
	switch chatModel {
	case LightChatModel:
		chat.Digest = LightChatDigest
	case EmbeddingModel:
		chat.Digest = EmbeddingDigest
	}
	return []Spec{
		chat,
		{Name: EmbeddingModel, Digest: EmbeddingDigest, Role: "embedding"},
	}
}

// Ensure verifies all specs are present, pulling missing models and checking
// pinned digests before and after download.
func Ensure(ctx context.Context, c *Client, specs []Spec, progress func(Event)) ([]Resolved, error) {
	if c == nil {
		return nil, fmt.Errorf("localmodels: nil client")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tags, err := c.Tags(ctx)
	if err != nil {
		return nil, err
	}
	find := func(model string) (Tag, bool) {
		for _, t := range tags {
			if MatchName(t.Name, model) || (t.Model != "" && MatchName(t.Model, model)) {
				return t, true
			}
		}
		return Tag{}, false
	}
	checkDigest := func(spec Spec, tag Tag) error {
		if spec.Digest != "" && tag.Digest != "" && tag.Digest != spec.Digest {
			return fmt.Errorf("model %s digest mismatch: have %s, want pinned %s (upstream may have changed; review before updating the pin)", spec.Name, tag.Digest, spec.Digest)
		}
		return nil
	}

	resolved := make([]Resolved, 0, len(specs))
	for _, spec := range specs {
		if tag, ok := find(spec.Name); ok {
			if err := checkDigest(spec, tag); err != nil {
				return nil, err
			}
			if progress != nil {
				progress(Event{Model: spec.Name, Status: "present", Digest: tag.Digest, Present: true})
			}
			resolved = append(resolved, Resolved{Name: spec.Name, Digest: tag.Digest, Role: spec.Role})
			continue
		}

		if err := c.Pull(ctx, spec.Name, func(ev PullEvent) {
			if progress != nil {
				progress(Event{Model: spec.Name, Status: ev.Status, Completed: ev.Completed, Total: ev.Total, Digest: ev.Digest})
			}
		}); err != nil {
			return nil, err
		}
		// Re-list after the pull to verify presence and digest.
		tags, err = c.Tags(ctx)
		if err != nil {
			return nil, err
		}
		tag, ok := find(spec.Name)
		if !ok {
			return nil, fmt.Errorf("model %s was pulled but is not listed by /api/tags", spec.Name)
		}
		if err := checkDigest(spec, tag); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(Event{Model: spec.Name, Status: "ready", Digest: tag.Digest, Present: true})
		}
		resolved = append(resolved, Resolved{Name: spec.Name, Digest: tag.Digest, Role: spec.Role})
	}
	return resolved, nil
}

// FindBinary locates an ollama executable on PATH or in common install dirs.
func FindBinary() (string, error) {
	if p, err := exec.LookPath("ollama"); err == nil && isExecutable(p) {
		return p, nil
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/Ollama.app/Contents/Resources/ollama",
			"/opt/homebrew/bin/ollama",
			"/usr/local/bin/ollama",
		}
	case "windows":
		candidates = []string{
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Ollama", "ollama.exe"),
		}
	default:
		candidates = []string{
			"/usr/local/bin/ollama",
			"/usr/bin/ollama",
			"/opt/ollama/bin/ollama",
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "ollama"))
	}
	for _, p := range candidates {
		if p != "" && isExecutable(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("ollama executable not found (install Ollama from https://ollama.com/download)")
}

func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return fi.Mode()&0111 != 0
}
