// Package localmodels talks to the Ollama HTTP API to inspect and provision
// local models for `aibutler up`.
package localmodels

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is Ollama's default loopback endpoint.
	DefaultBaseURL = "http://127.0.0.1:11434"
)

// Tag is one model entry from /api/tags.
type Tag struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// PullEvent is one NDJSON progress line from /api/pull.
type PullEvent struct {
	Status    string `json:"status"`
	Digest    string `json:"digest"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
	Error     string `json:"error"`
}

// Client is a minimal Ollama HTTP API client.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient constructs a client for baseURL (defaults to DefaultBaseURL).
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: NormalizeBaseURL(baseURL),
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// NormalizeBaseURL trims trailing slashes and strips an OpenAI-compatible
// /v1/chat/completions or /v1 suffix if a config value included one.
func NormalizeBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultBaseURL
	}
	s = strings.TrimRight(s, "/")
	for _, suffix := range []string{"/v1/chat/completions", "/v1/embeddings", "/api/embed", "/v1"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			break
		}
	}
	if s == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(s, "/")
}

// Tags lists installed models.
func (c *Client) Tags(ctx context.Context) ([]Tag, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	client := c.httpClient(10 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: list models: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("ollama: /api/tags returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Models []Tag `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("ollama: decode tags: %w", err)
	}
	return out.Models, nil
}

// Reachable reports whether /api/tags answers 200.
func (c *Client) Reachable(ctx context.Context) error {
	_, err := c.Tags(ctx)
	return err
}

// MatchName reports whether an installed model name satisfies want,
// treating a missing :latest tag as equivalent.
func MatchName(installed, want string) bool {
	if installed == want {
		return true
	}
	if !strings.Contains(want, ":") && installed == want+":latest" {
		return true
	}
	if !strings.Contains(installed, ":") && installed+":latest" == want {
		return true
	}
	return false
}

// Has reports whether a model is installed and returns its tag entry.
func (c *Client) Has(ctx context.Context, model string) (bool, Tag, error) {
	tags, err := c.Tags(ctx)
	if err != nil {
		return false, Tag{}, err
	}
	for _, t := range tags {
		if MatchName(t.Name, model) || (t.Model != "" && MatchName(t.Model, model)) {
			return true, t, nil
		}
	}
	return false, Tag{}, nil
}

func (c *Client) httpClient(timeout time.Duration) *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: timeout}
}

// Pull downloads model through Ollama's streaming /api/pull endpoint. Long
// pulls are bounded by ctx, not by the client's metadata timeout.
func (c *Client) Pull(ctx context.Context, model string, progress func(PullEvent)) error {
	payload, err := json.Marshal(map[string]any{"name": model, "stream": true})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/pull", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 0}
	if c.HTTP != nil && c.HTTP.Transport != nil {
		client.Transport = c.HTTP.Transport
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ollama: pull %s: %w", model, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("ollama: pull %s returned %d: %s", model, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	sawSuccess := false
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev PullEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return fmt.Errorf("ollama: pull %s: decode progress: %w", model, err)
		}
		if ev.Error != "" {
			return fmt.Errorf("ollama: pull %s: %s", model, ev.Error)
		}
		if ev.Status == "success" {
			sawSuccess = true
		}
		if progress != nil {
			progress(ev)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("ollama: pull %s: %w", model, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = sawSuccess // acceptable to rely on final tags verification after the stream
	return nil
}
