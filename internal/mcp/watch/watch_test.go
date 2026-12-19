package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LumabyteCo/aibutler/testutil"
)

func toolDigest(name string, required, props []string) ToolDigest {
	// The hash only needs to differ when the schema differs; encode the sets.
	in, _ := json.Marshal(map[string]interface{}{"required": required, "properties": props})
	return ToolDigest{
		Name:       name,
		InputHash:  string(in),
		Required:   append([]string(nil), required...),
		Properties: append([]string(nil), props...),
	}
}

func TestDiffSurfacesAdditiveIsCompatible(t *testing.T) {
	prev := Surface{Tools: []ToolDigest{toolDigest("compose_prompt", []string{"prompt"}, []string{"prompt"})}}
	next := Surface{Tools: []ToolDigest{
		toolDigest("compose_prompt", []string{"prompt"}, []string{"prompt", "stretch", "task"}),
		toolDigest("attack_premise", []string{"problem"}, []string{"problem"}),
	}}
	d := DiffSurfaces(prev, next)
	if !d.Compatible() {
		t.Fatalf("additive change flagged as breaking: %v", d.NeedsAttention)
	}
	if len(d.AddedTools) != 1 || d.AddedTools[0] != "attack_premise" {
		t.Errorf("added = %v", d.AddedTools)
	}
	if len(d.ChangedTools) != 1 || strings.Join(d.ChangedTools[0].AddedProps, ",") != "stretch,task" {
		t.Errorf("changed = %+v", d.ChangedTools)
	}
	if !strings.Contains(d.Describe(), "stretch") {
		t.Errorf("describe = %q", d.Describe())
	}
}

func TestDiffSurfacesBreakingNeedsAttention(t *testing.T) {
	prev := Surface{Tools: []ToolDigest{
		toolDigest("compose_prompt", []string{"prompt"}, []string{"prompt", "legacy_flag"}),
		toolDigest("old_tool", nil, []string{"x"}),
	}}
	next := Surface{Tools: []ToolDigest{
		toolDigest("compose_prompt", []string{"prompt", "platform"}, []string{"prompt", "platform"}),
	}}
	d := DiffSurfaces(prev, next)
	if d.Compatible() {
		t.Fatal("removed tool/property must not be compatible")
	}
	joined := strings.Join(d.NeedsAttention, " | ")
	for _, want := range []string{"tool removed: old_tool", "removed input properties legacy_flag", "newly required fields platform"} {
		if !strings.Contains(joined, want) {
			t.Errorf("NeedsAttention missing %q: %s", want, joined)
		}
	}
}

func TestSemverGreater(t *testing.T) {
	if !semverGreater("1.18.0", "1.17.0") || semverGreater("1.17.0", "1.18.0") {
		t.Error("minor comparison wrong")
	}
	if !semverGreater("v2.0.0", "1.99.99") || semverGreater("1.2.3", "1.2.3") {
		t.Error("major/equal comparison wrong")
	}
	if semverGreater("dev", "1.0.0") {
		t.Error("unparseable versions must not compare greater")
	}
}

func TestGitHubUpstream(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits"):
			fmt.Fprint(w, `[{"sha":"b68e05a1234567890","html_url":"https://github.com/x/y/commit/b68e05a","commit":{"message":"Phase 5: prompt habits\n\nbody","committer":{"date":"2026-12-16T08:55:51Z"}}}]`)
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			fmt.Fprint(w, `{"tag_name":"v1.18.0","name":"v1.18.0 — task profiles","body":"Adds task profiles","published_at":"2026-12-14T07:29:13Z"}`)
		case strings.HasSuffix(r.URL.Path, "/CHANGELOG.md"):
			fmt.Fprint(w, "# Changelog\n\n## [1.18.0]\n\nAdds list_tasks.\n\n## [1.17.0]\n\nold")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	up := &GitHubUpstream{APIBase: srv.URL, RawBase: srv.URL, Token: "tok"}
	ctx := context.Background()
	c, err := up.LatestCommit(ctx, "LumabyteCo/clarifyprompt-mcp")
	if err != nil || len(c.SHA) < 7 || !strings.HasPrefix(c.Message, "Phase 5") {
		t.Fatalf("commit = %+v err=%v", c, err)
	}
	if gotAuth != "Bearer tok" {
		t.Errorf("auth header = %q", gotAuth)
	}
	rel, err := up.LatestRelease(ctx, "LumabyteCo/clarifyprompt-mcp")
	if err != nil || rel.Tag != "v1.18.0" || rel.Body != "Adds task profiles" {
		t.Fatalf("release = %+v err=%v", rel, err)
	}
	md, err := up.Changelog(ctx, "LumabyteCo/clarifyprompt-mcp", c.SHA)
	if err != nil || !strings.Contains(TopChangelogSection(md), "list_tasks") {
		t.Fatalf("changelog = %q err=%v", md, err)
	}
	if strings.Contains(TopChangelogSection(md), "old") {
		t.Error("top section leaked the next release")
	}
}

type fakeUpstream struct {
	mu        sync.Mutex
	commit    Commit
	rel       Release
	changelog string
}

func (f *fakeUpstream) LatestCommit(context.Context, string) (Commit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.commit, nil
}
func (f *fakeUpstream) LatestRelease(context.Context, string) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rel, nil
}
func (f *fakeUpstream) Changelog(context.Context, string, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changelog, nil
}

func TestRunnerBaselineThenChange(t *testing.T) {
	db := testutil.TestDB(t).Conn()
	up := &fakeUpstream{
		commit:    Commit{SHA: "aaaaaaa111", Message: "v1.18.0 release"},
		rel:       Release{Tag: "v1.18.0", Name: "task profiles", Body: "Adds list_tasks."},
		changelog: "## [1.18.0]\n\nAdds list_tasks.",
	}
	baseSurface := Surface{
		ServerVersion: "1.18.0", ProtocolVersion: "2025-06-18",
		Tools: []ToolDigest{toolDigest("compose_prompt", []string{"prompt"}, []string{"prompt"})},
	}
	var notified []string
	captureCalls := 0
	runner := &Runner{
		Upstream: up,
		Store:    NewStore(db),
		Capture: func(context.Context, string, bool) (Surface, error) {
			captureCalls++
			return baseSurface, nil
		},
		Notify: func(_ context.Context, text string) error {
			notified = append(notified, text)
			return nil
		},
	}

	ctx := context.Background()
	// 1. Baseline.
	res, err := runner.Check(ctx, "clarifyprompt", "LumabyteCo/clarifyprompt-mcp")
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	if res.Changed || !strings.Contains(res.Summary, "Now watching") || len(notified) != 1 {
		t.Fatalf("baseline res=%+v notified=%d", res, len(notified))
	}

	// 2. Same upstream: silent.
	res, err = runner.Check(ctx, "clarifyprompt", "LumabyteCo/clarifyprompt-mcp")
	if err != nil || res.Changed || res.Summary != "" || len(notified) != 1 {
		t.Fatalf("unchanged check res=%+v err=%v notified=%d", res, err, len(notified))
	}

	// 3. New release with an added tool and an optional param.
	up.mu.Lock()
	up.commit = Commit{SHA: "bbbbbbb222", Message: "Phase 5: attack_premise"}
	up.rel = Release{Tag: "v1.19.0", Name: "prompt habits"}
	up.mu.Unlock()
	baseSurface = Surface{
		ServerVersion: "1.18.0", ProtocolVersion: "2025-06-18",
		Tools: []ToolDigest{
			toolDigest("compose_prompt", []string{"prompt"}, []string{"prompt", "stretch"}),
			toolDigest("attack_premise", []string{"problem"}, []string{"problem"}),
		},
	}
	res, err = runner.Check(ctx, "clarifyprompt", "LumabyteCo/clarifyprompt-mcp")
	if err != nil {
		t.Fatalf("change: %v", err)
	}
	if !res.Changed || !strings.Contains(res.Summary, "v1.18.0 → v1.19.0") {
		t.Fatalf("change summary = %s", res.Summary)
	}
	for _, want := range []string{"attack_premise", "COMPATIBLE", "update/restart the MCP server"} {
		if !strings.Contains(res.Summary, want) {
			t.Errorf("summary missing %q:\n%s", want, res.Summary)
		}
	}
	if len(notified) != 2 {
		t.Errorf("notifications = %d, want 2", len(notified))
	}

	// 4. A removal must be flagged.
	up.mu.Lock()
	up.commit = Commit{SHA: "ccccccc333", Message: "drop compose_prompt"}
	up.rel = Release{Tag: "v2.0.0", Name: "breaking"}
	up.mu.Unlock()
	baseSurface = Surface{
		ServerVersion: "2.0.0", ProtocolVersion: "2025-06-18",
		Tools: []ToolDigest{toolDigest("attack_premise", []string{"problem"}, []string{"problem"})},
	}
	res, err = runner.Check(ctx, "clarifyprompt", "LumabyteCo/clarifyprompt-mcp")
	if err != nil {
		t.Fatalf("breaking: %v", err)
	}
	if !strings.Contains(res.Summary, "NEEDS ATTENTION") || !strings.Contains(res.Summary, "tool removed: compose_prompt") {
		t.Errorf("breaking summary = %s", res.Summary)
	}
}

func TestRunnerCaptureFailureKeepsSnapshot(t *testing.T) {
	db := testutil.TestDB(t).Conn()
	up := &fakeUpstream{commit: Commit{SHA: "aaaaaaa111", Message: "init"}, rel: Release{Tag: "v1.0.0"}}
	surface := Surface{ServerVersion: "1.0.0", Tools: []ToolDigest{toolDigest("t", nil, []string{"a"})}}
	fail := false
	runner := &Runner{
		Upstream: up,
		Store:    NewStore(db),
		Capture: func(context.Context, string, bool) (Surface, error) {
			if fail {
				return Surface{}, fmt.Errorf("server not connected")
			}
			return surface, nil
		},
	}
	ctx := context.Background()
	if _, err := runner.Check(ctx, "srv", "o/r"); err != nil {
		t.Fatal(err)
	}
	fail = true
	up.mu.Lock()
	up.commit = Commit{SHA: "bbbbbbb222", Message: "next"}
	up.mu.Unlock()
	res, err := runner.Check(ctx, "srv", "o/r")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Summary, "removed tools") {
		t.Errorf("capture failure produced false removals:\n%s", res.Summary)
	}
	if !strings.Contains(res.Summary, "surface not verified") {
		t.Errorf("summary should say the surface was not verified:\n%s", res.Summary)
	}
}
