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
	// Catalog thresholds encode the curation filters: local models only,
	// tools-capable for chat, small enough for an 8 GB laptop. Checked against
	// https://ollama.com/search?c=local&c=tools&s=8 on 2026-12-20.
	MaxChatSizeMB      = 4096
	MaxEmbeddingSizeMB = 1024

	// PreferredChatModel is the first choice on a fresh machine.
	PreferredChatModel  = "qwen3.5:2b-q8_0"
	PreferredChatDigest = "0689d44085e06d165161a8a9a1731344278cfb5aade63a3c3dbdb48ab54b130a"

	// EmbeddingModel is the preferred local embedding model.
	EmbeddingModel  = "nomic-embed-text:v1.5"
	EmbeddingDigest = "0a109f422b47e3a30ba2b10eca18548e944e8a23073ee3f3e947efcf3c45e59f"

	// Backwards-compatible aliases used by older tests/callers.
	LightChatModel  = PreferredChatModel
	LightChatDigest = PreferredChatDigest
)

// Spec describes a model that should be installed. An empty Digest skips
// pin verification (used for user-requested custom models).
type Spec struct {
	Name   string
	Digest string
	Role   string
}

// ModelOption is a curated catalog entry with its provenance metadata.
type ModelOption struct {
	Spec
	SizeMB       int
	Capabilities []string
	Note         string
}

// ChatCatalog returns the ordered fallback list of local, tools-capable chat
// models. Filters: local (not cloud), tools capability, download <= 4 GB.
// Digest pins are the full manifest SHA-256 (matching the 12-char prefix on
// ollama.com/library/<model>/tags); they are re-verified via /api/tags.
func ChatCatalog() []ModelOption {
	return []ModelOption{
		{
			Spec:         Spec{Name: PreferredChatModel, Digest: PreferredChatDigest, Role: "chat"},
			SizeMB:       2700,
			Capabilities: []string{"tools", "vision", "thinking"},
			Note:         "Qwen 3.5 2B (Q8_0) — current small multimodal model, 256K context",
		},
		{
			Spec:         Spec{Name: "qwen3:4b", Digest: "359d7dd4bcdab3d86b87d73ac27966f4dbb9f5efdfcc75d34a8764a09474fae7", Role: "chat"},
			SizeMB:       2500,
			Capabilities: []string{"tools", "thinking"},
			Note:         "Qwen3 4B — reliable tools/thinking model, 256K context",
		},
		{
			Spec:         Spec{Name: "llama3.2:3b", Digest: "a80c4f17acd55265feec403c7aef86be0c25983ab279d83f3bcd3abbcb5b8b72", Role: "chat"},
			SizeMB:       2048,
			Capabilities: []string{"tools"},
			Note:         "Llama 3.2 3B — widely cached, fast tool calling",
		},
		{
			Spec:         Spec{Name: "lfm3:1.7b-q8_0", Digest: "a329e3b38ec2bb26c1bcd74c84acca3a8965e4d7d22c5b2f70ab5bcedc399984", Role: "chat"},
			SizeMB:       1800,
			Capabilities: []string{"tools", "thinking"},
			Note:         "LFM3 1.7B — edge model for fast tool calling, 256K context",
		},
		{
			Spec:         Spec{Name: "qwen3:1.7b", Digest: "8f68893c685c3ddff2aa3fffce2aa60a30bb2da65ca488b61fff134a4d1730e7", Role: "chat"},
			SizeMB:       1400,
			Capabilities: []string{"tools", "thinking"},
			Note:         "Qwen3 1.7B — ultra-light tools fallback",
		},
		{
			Spec:         Spec{Name: "qwen2.5:3b", Digest: "357c53fb659c5076de1d65ccb0b397446227b71a42be9d1603d46168015c9e4b", Role: "chat"},
			SizeMB:       1900,
			Capabilities: []string{"tools"},
			Note:         "Qwen2.5 3B — older stable tools fallback",
		},
	}
}

// EmbeddingCatalog returns ordered local embedding model fallbacks. Filters:
// local, embedding capability, download <= 1 GB.
func EmbeddingCatalog() []ModelOption {
	return []ModelOption{
		{
			Spec:         Spec{Name: EmbeddingModel, Digest: EmbeddingDigest, Role: "embedding"},
			SizeMB:       274,
			Capabilities: []string{"embedding"},
			Note:         "nomic-embed-text v1.5 — default memory embedding model",
		},
		{
			Spec:         Spec{Name: "embeddinggemma-2:270m-q8_0-text", Digest: "c21dd30c1e38444d3b4faa091407b6fa97221447b4965d74931d43d7f09bbbfd", Role: "embedding"},
			SizeMB:       304,
			Capabilities: []string{"embedding"},
			Note:         "EmbeddingGemma 2 270M — modern small text embedding fallback",
		},
		{
			Spec:         Spec{Name: "mxbai-embed-large:latest", Digest: "468836162de7f81e041c43663fedbbba921dcea9b9fefea135685a39b2d83dd8", Role: "embedding"},
			SizeMB:       670,
			Capabilities: []string{"embedding"},
			Note:         "mxbai-embed-large — larger embedding fallback",
		},
		{
			Spec:         Spec{Name: "all-minilm:l6-v2", Digest: "1b226e2802dbb772b5fc32a58f103ca1804ef7501331012de126ab22f67475ef", Role: "embedding"},
			SizeMB:       46,
			Capabilities: []string{"embedding"},
			Note:         "all-MiniLM L6-v2 — tiny last-resort embedding fallback",
		},
	}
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

// Resolved is a model verified present after Ensure/EnsureFirst.
type Resolved struct {
	Name   string
	Digest string
	Role   string
}

// ChatSpecs returns the ordered chat fallback specs. A user-requested custom
// chat model is tried first (unpinned), followed by the curated catalog so a
// single unavailable/unsupported model never blocks startup.
func ChatSpecs(custom string) []Spec {
	custom = strings.TrimSpace(custom)
	var specs []Spec
	seen := map[string]bool{}
	add := func(s Spec) {
		if s.Name == "" || seen[s.Name] {
			return
		}
		seen[s.Name] = true
		specs = append(specs, s)
	}
	if custom != "" {
		spec := Spec{Name: custom, Role: "chat"}
		for _, opt := range ChatCatalog() {
			if opt.Name == custom {
				spec.Digest = opt.Digest
				break
			}
		}
		add(spec)
	}
	for _, opt := range ChatCatalog() {
		add(opt.Spec)
	}
	return specs
}

// EmbeddingSpecs returns the ordered embedding fallback specs.
func EmbeddingSpecs() []Spec {
	var specs []Spec
	for _, opt := range EmbeddingCatalog() {
		specs = append(specs, opt.Spec)
	}
	return specs
}

// DefaultSpecs returns the first-choice chat + embedding specs (kept for
// callers/tests that only need the preferred pair).
func DefaultSpecs(chatModel string) []Spec {
	cs := ChatSpecs(chatModel)
	es := EmbeddingSpecs()
	return []Spec{cs[0], es[0]}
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

// EnsureFirst picks the first usable model from specs: an already-installed
// candidate with a matching digest is preferred (offline/fast path), then
// missing candidates are pulled in order with pull failures and digest
// mismatches falling through to the next candidate. If every pinned
// candidate fails/mismatches but a candidate is nevertheless present (for
// example an upstream tag moved), it is returned as an unverified fallback
// with a warning so startup is never blocked.
func EnsureFirst(ctx context.Context, c *Client, specs []Spec, progress func(Event)) (Resolved, []string, error) {
	if c == nil {
		return Resolved{}, nil, fmt.Errorf("localmodels: nil client")
	}
	if err := ctx.Err(); err != nil {
		return Resolved{}, nil, err
	}
	if len(specs) == 0 {
		return Resolved{}, nil, fmt.Errorf("localmodels: no candidate models")
	}
	tags, err := c.Tags(ctx)
	if err != nil {
		return Resolved{}, nil, err
	}
	var warnings []string
	find := func(model string) (Tag, bool) {
		for _, t := range tags {
			if MatchName(t.Name, model) || (t.Model != "" && MatchName(t.Model, model)) {
				return t, true
			}
		}
		return Tag{}, false
	}
	digestOK := func(spec Spec, tag Tag) bool {
		return spec.Digest == "" || tag.Digest == "" || tag.Digest == spec.Digest
	}

	// 1. Prefer an already-installed candidate with a matching pin.
	for _, spec := range specs {
		if tag, ok := find(spec.Name); ok {
			if digestOK(spec, tag) {
				if progress != nil {
					progress(Event{Model: spec.Name, Status: "present", Digest: tag.Digest, Present: true})
				}
				return Resolved{Name: spec.Name, Digest: tag.Digest, Role: spec.Role}, warnings, nil
			}
			warnings = append(warnings, fmt.Sprintf("%s: installed digest %s does not match pinned %s", spec.Name, shortDigest(tag.Digest), shortDigest(spec.Digest)))
		}
	}

	type unverifiedCandidate struct {
		spec Spec
		tag  Tag
	}
	var unverified []unverifiedCandidate

	// 2. Pull missing candidates in order; fall through on errors/mismatch.
	for _, spec := range specs {
		tag, installed := find(spec.Name)
		if installed {
			if !digestOK(spec, tag) {
				unverified = append(unverified, unverifiedCandidate{spec: spec, tag: tag})
			}
			continue
		}
		err := c.Pull(ctx, spec.Name, func(ev PullEvent) {
			if progress != nil {
				progress(Event{Model: spec.Name, Status: ev.Status, Completed: ev.Completed, Total: ev.Total, Digest: ev.Digest})
			}
		})
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: pull failed: %v", spec.Name, err))
			continue
		}
		tags, err = c.Tags(ctx)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: list after pull failed: %v", spec.Name, err))
			continue
		}
		tag, ok := find(spec.Name)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s: pulled but not listed by /api/tags", spec.Name))
			continue
		}
		if digestOK(spec, tag) {
			if progress != nil {
				progress(Event{Model: spec.Name, Status: "ready", Digest: tag.Digest, Present: true})
			}
			return Resolved{Name: spec.Name, Digest: tag.Digest, Role: spec.Role}, warnings, nil
		}
		warnings = append(warnings, fmt.Sprintf("%s: pulled digest %s does not match pinned %s", spec.Name, shortDigest(tag.Digest), shortDigest(spec.Digest)))
		unverified = append(unverified, unverifiedCandidate{spec: spec, tag: tag})
	}

	// 3. Last resort: a candidate is present but its digest drifted upstream.
	if len(unverified) > 0 {
		cand := unverified[0]
		warnings = append(warnings, fmt.Sprintf("%s: using unpinned fallback (digest %s); upstream tag changed — review the model before trusting it", cand.spec.Name, shortDigest(cand.tag.Digest)))
		if progress != nil {
			progress(Event{Model: cand.spec.Name, Status: "ready", Digest: cand.tag.Digest, Present: true})
		}
		return Resolved{Name: cand.spec.Name, Digest: cand.tag.Digest, Role: cand.spec.Role}, warnings, nil
	}
	if len(warnings) == 0 {
		warnings = append(warnings, "no candidate models available")
	}
	return Resolved{}, warnings, fmt.Errorf("no usable model found (%s)", strings.Join(warnings, "; "))
}

func shortDigest(d string) string {
	if len(d) > 12 {
		return d[:12]
	}
	return d
}

// LooksLikeEmbedding filters embeddings out of the installed chat fallback.
func LooksLikeEmbedding(name string) bool {
	n := strings.ToLower(name)
	for _, marker := range []string{"embed", "minilm", "bge-", "snowflake-arctic"} {
		if strings.Contains(n, marker) {
			return true
		}
	}
	return false
}

// FirstInstalledChat returns the first installed non-embedding model name.
// Used only as an unverified last resort when every curated candidate fails.
func FirstInstalledChat(tags []Tag) (string, bool) {
	for _, t := range tags {
		name := t.Name
		if name == "" {
			name = t.Model
		}
		if name != "" && !LooksLikeEmbedding(name) {
			return name, true
		}
	}
	return "", false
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
