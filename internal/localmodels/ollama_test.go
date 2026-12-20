package localmodels

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeOllama struct {
	mu          sync.Mutex
	models      []Tag
	pullErr     string
	pulled      []string
	pullDig     string
	pullSize    int64
	failPullFor map[string]bool
	pullDigFor  map[string]string
	pullSizeFor map[string]int64
}

func (f *fakeOllama) handler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/tags":
		f.mu.Lock()
		models := append([]Tag(nil), f.models...)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
	case "/api/pull":
		var req struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.pulled = append(f.pulled, req.Name)
		pullErr, pullDig, pullSize := f.pullErr, f.pullDig, f.pullSize
		if d, ok := f.pullDigFor[req.Name]; ok {
			pullDig = d
		}
		if sz, ok := f.pullSizeFor[req.Name]; ok {
			pullSize = sz
		}
		fail := f.failPullFor[req.Name]
		f.mu.Unlock()
		if fail {
			http.Error(w, "simulated pull failure", http.StatusInternalServerError)
			return
		}
		if pullErr != "" {
			http.Error(w, pullErr, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		flusher, _ := w.(http.Flusher)
		fmt.Fprintf(w, `{"status":"pulling manifest"}`+"\n")
		if flusher != nil {
			flusher.Flush()
		}
		if pullSize > 0 {
			fmt.Fprintf(w, `{"status":"downloading","digest":"sha256:abc","total":%d,"completed":%d}`+"\n", pullSize, pullSize/2)
		}
		fmt.Fprintf(w, `{"status":"success"}`+"\n")
		f.mu.Lock()
		f.models = append(f.models, Tag{Name: req.Name, Model: req.Name, Digest: pullDig, Size: pullSize})
		f.mu.Unlock()
	default:
		http.NotFound(w, r)
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := map[string]string{
		"":                          DefaultBaseURL,
		"http://localhost:11434/":   "http://localhost:11434",
		"http://127.0.0.1:11500/v1": "http://127.0.0.1:11500",
		"http://127.0.0.1:11500/v1/chat/completions": "http://127.0.0.1:11500",
		"http://127.0.0.1:11500/api/embed":           "http://127.0.0.1:11500",
	}
	for in, want := range cases {
		if got := NormalizeBaseURL(in); got != want {
			t.Errorf("NormalizeBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchName(t *testing.T) {
	if !MatchName("llama3.2:3b", "llama3.2:3b") || !MatchName("llama3.2:latest", "llama3.2") || !MatchName("llama3.2", "llama3.2:latest") {
		t.Error("expected equivalent names to match")
	}
	if MatchName("llama3.2:3b", "qwen2.5:7b") {
		t.Error("different models matched")
	}
}

func TestTagsHasAndPullProgress(t *testing.T) {
	f := &fakeOllama{
		models:   []Tag{{Name: LightChatModel, Model: LightChatModel, Digest: LightChatDigest, Size: 100}},
		pullDig:  EmbeddingDigest,
		pullSize: 1000,
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	c := NewClient(srv.URL + "/")

	if err := c.Reachable(context.Background()); err != nil {
		t.Fatalf("Reachable: %v", err)
	}
	ok, tag, err := c.Has(context.Background(), LightChatModel)
	if err != nil || !ok || tag.Digest != LightChatDigest {
		t.Fatalf("Has = %v %+v %v", ok, tag, err)
	}
	if ok, _, err := c.Has(context.Background(), EmbeddingModel); err != nil || ok {
		t.Fatalf("embedding should not be installed yet: ok=%v err=%v", ok, err)
	}

	var events []PullEvent
	if err := c.Pull(context.Background(), EmbeddingModel, func(ev PullEvent) { events = append(events, ev) }); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if len(events) < 2 || events[len(events)-1].Status != "success" {
		t.Errorf("pull events = %+v", events)
	}
	if ok, _, err := c.Has(context.Background(), EmbeddingModel); err != nil || !ok {
		t.Fatalf("embedding missing after pull: ok=%v err=%v", ok, err)
	}
}

func TestPullStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"status":"downloading"}`)
		fmt.Fprintln(w, `{"error":"network unreachable"}`)
	}))
	defer srv.Close()
	err := NewClient(srv.URL).Pull(context.Background(), "x", nil)
	if err == nil || !strings.Contains(err.Error(), "network unreachable") {
		t.Fatalf("Pull err = %v, want stream error", err)
	}
}

func TestEnsureSkipsPresentAndPullsMissing(t *testing.T) {
	f := &fakeOllama{
		models:   []Tag{{Name: LightChatModel, Digest: LightChatDigest}},
		pullDig:  EmbeddingDigest,
		pullSize: 2048,
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	c := NewClient(srv.URL)

	var progress []Event
	resolved, err := Ensure(context.Background(), c, DefaultSpecs(""), func(ev Event) { progress = append(progress, ev) })
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if len(resolved) != 2 || resolved[0].Name != LightChatModel || resolved[1].Name != EmbeddingModel {
		t.Errorf("resolved = %+v", resolved)
	}
	if len(f.pulled) != 1 || f.pulled[0] != EmbeddingModel {
		t.Errorf("pulled = %v, want only embedding", f.pulled)
	}
	sawPresent, sawReady := false, false
	for _, ev := range progress {
		if ev.Model == LightChatModel && ev.Present {
			sawPresent = true
		}
		if ev.Model == EmbeddingModel && ev.Status == "ready" {
			sawReady = true
		}
	}
	if !sawPresent || !sawReady {
		t.Errorf("progress events missing present/ready: %+v", progress)
	}
}

func TestEnsureRejectsDigestMismatch(t *testing.T) {
	f := &fakeOllama{
		models: []Tag{{Name: LightChatModel, Digest: "deadbeef"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	_, err := Ensure(context.Background(), NewClient(srv.URL), DefaultSpecs(""), nil)
	if err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("Ensure err = %v, want digest mismatch", err)
	}
}

func TestEnsureCustomModelUnpinned(t *testing.T) {
	f := &fakeOllama{pullDig: "customdigest"}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	specs := []Spec{{Name: "my-custom:latest", Role: "chat"}}
	resolved, err := Ensure(context.Background(), NewClient(srv.URL), specs, nil)
	if err != nil {
		t.Fatalf("Ensure custom: %v", err)
	}
	if len(resolved) != 1 || resolved[0].Digest != "customdigest" {
		t.Errorf("resolved = %+v", resolved)
	}
}

func TestCatalogFilterCriteriaAndPins(t *testing.T) {
	hex64 := func(s string) bool {
		if len(s) != 64 {
			return false
		}
		for _, c := range s {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false
			}
		}
		return true
	}
	seen := map[string]bool{}
	for _, opt := range ChatCatalog() {
		if seen[opt.Name] {
			t.Errorf("duplicate chat catalog model %q", opt.Name)
		}
		seen[opt.Name] = true
		if opt.SizeMB <= 0 || opt.SizeMB > MaxChatSizeMB {
			t.Errorf("%s size %dMB exceeds chat filter %dMB", opt.Name, opt.SizeMB, MaxChatSizeMB)
		}
		if !hex64(opt.Digest) {
			t.Errorf("%s digest %q is not a 64-hex manifest SHA", opt.Name, opt.Digest)
		}
		hasTools := false
		for _, c := range opt.Capabilities {
			if c == "tools" {
				hasTools = true
			}
		}
		if !hasTools {
			t.Errorf("%s missing tools capability in catalog metadata", opt.Name)
		}
	}
	if ChatCatalog()[0].Name != PreferredChatModel {
		t.Errorf("first chat candidate = %q, want %q", ChatCatalog()[0].Name, PreferredChatModel)
	}
	seen = map[string]bool{}
	for _, opt := range EmbeddingCatalog() {
		if seen[opt.Name] {
			t.Errorf("duplicate embedding catalog model %q", opt.Name)
		}
		seen[opt.Name] = true
		if opt.SizeMB <= 0 || opt.SizeMB > MaxEmbeddingSizeMB {
			t.Errorf("%s size %dMB exceeds embedding filter %dMB", opt.Name, opt.SizeMB, MaxEmbeddingSizeMB)
		}
		if !hex64(opt.Digest) {
			t.Errorf("%s digest %q is not a 64-hex manifest SHA", opt.Name, opt.Digest)
		}
	}
}

func TestChatSpecsCustomFirstThenCatalog(t *testing.T) {
	specs := ChatSpecs("my-custom:latest")
	if len(specs) != len(ChatCatalog())+1 {
		t.Fatalf("len(ChatSpecs) = %d, want %d", len(specs), len(ChatCatalog())+1)
	}
	if specs[0].Name != "my-custom:latest" || specs[0].Digest != "" {
		t.Errorf("custom spec = %+v", specs[0])
	}
	// A custom name equal to a catalog entry keeps its pin and no duplicate.
	specs = ChatSpecs(PreferredChatModel)
	if specs[0].Digest != PreferredChatDigest {
		t.Errorf("catalog custom spec lost digest pin: %+v", specs[0])
	}
	seen := map[string]bool{}
	for _, s := range specs {
		if seen[s.Name] {
			t.Errorf("duplicate spec %q", s.Name)
		}
		seen[s.Name] = true
	}
}

func TestEnsureFirstFallsBackWhenPullFails(t *testing.T) {
	first := ChatCatalog()[0]
	second := ChatCatalog()[1]
	f := &fakeOllama{
		failPullFor: map[string]bool{first.Name: true},
		pullDigFor:  map[string]string{second.Name: second.Digest},
		pullSizeFor: map[string]int64{second.Name: 1000},
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()

	specs := []Spec{first.Spec, second.Spec}
	var events []Event
	res, warnings, err := EnsureFirst(context.Background(), NewClient(srv.URL), specs, func(ev Event) { events = append(events, ev) })
	if err != nil {
		t.Fatalf("EnsureFirst: %v", err)
	}
	if res.Name != second.Name || res.Digest != second.Digest {
		t.Errorf("resolved = %+v, want %s", res, second.Name)
	}
	if len(warnings) == 0 || !strings.Contains(strings.Join(warnings, ";"), first.Name) {
		t.Errorf("warnings = %v, want first pull failure noted", warnings)
	}
	if len(f.pulled) != 2 || f.pulled[0] != first.Name || f.pulled[1] != second.Name {
		t.Errorf("pulled = %v", f.pulled)
	}
	if len(events) == 0 {
		t.Error("expected progress events")
	}
}

func TestEnsureFirstPrefersInstalledWithMatchingPin(t *testing.T) {
	first := ChatCatalog()[0]
	second := ChatCatalog()[1]
	f := &fakeOllama{models: []Tag{
		{Name: first.Name, Digest: "wrongdigest"},
		{Name: second.Name, Digest: second.Digest},
	}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	res, warnings, err := EnsureFirst(context.Background(), NewClient(srv.URL), []Spec{first.Spec, second.Spec}, nil)
	if err != nil {
		t.Fatalf("EnsureFirst: %v", err)
	}
	if res.Name != second.Name {
		t.Errorf("resolved = %+v, want %s", res, second.Name)
	}
	if len(warnings) == 0 || !strings.Contains(strings.Join(warnings, ";"), first.Name) {
		t.Errorf("warnings = %v, want mismatch noted", warnings)
	}
	if len(f.pulled) != 0 {
		t.Errorf("should not pull when an installed candidate matched: %v", f.pulled)
	}
}

func TestEnsureFirstUnpinnedLastResortOnDrift(t *testing.T) {
	first := ChatCatalog()[0]
	f := &fakeOllama{models: []Tag{{Name: first.Name, Digest: "driftingdigest"}}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	res, warnings, err := EnsureFirst(context.Background(), NewClient(srv.URL), []Spec{first.Spec}, nil)
	if err != nil {
		t.Fatalf("EnsureFirst: %v", err)
	}
	if res.Name != first.Name || res.Digest != "driftingdigest" {
		t.Errorf("resolved = %+v", res)
	}
	if !strings.Contains(strings.Join(warnings, ";"), "unpinned fallback") {
		t.Errorf("warnings = %v, want unpinned fallback warning", warnings)
	}
}

func TestFirstInstalledChatSkipsEmbeddings(t *testing.T) {
	tags := []Tag{
		{Name: EmbeddingModel},
		{Name: "mxbai-embed-large:latest"},
		{Name: "qwen3:4b"},
	}
	if got, ok := FirstInstalledChat(tags); !ok || got != "qwen3:4b" {
		t.Errorf("FirstInstalledChat = %q %v, want qwen3:4b", got, ok)
	}
	if _, ok := FirstInstalledChat([]Tag{{Name: EmbeddingModel}}); ok {
		t.Error("embedding model should not be chosen as chat fallback")
	}
}
