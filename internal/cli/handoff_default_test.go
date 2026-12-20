package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/agent"
)

func TestBootstrapGeneratesHandoffTokenByDefault(t *testing.T) {
	t.Setenv("AIBUTLER_HANDOFF_TOKEN", "")
	app, err := Bootstrap(t.TempDir(), ":memory:")
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	t.Cleanup(app.Shutdown)
	if len(app.handoffToken) != 64 {
		t.Fatalf("default handoff token length = %d, want 64 hex chars", len(app.handoffToken))
	}
	if strings.Trim(app.handoffToken, "0123456789abcdef") != "" {
		t.Fatalf("handoff token is not hex: %q", app.handoffToken)
	}
}

func TestBootstrapUsesExplicitHandoffToken(t *testing.T) {
	t.Setenv("AIBUTLER_HANDOFF_TOKEN", "supplied-by-up")
	app, err := Bootstrap(t.TempDir(), ":memory:")
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	t.Cleanup(app.Shutdown)
	if app.handoffToken != "supplied-by-up" {
		t.Fatalf("handoff token = %q, want supplied value", app.handoffToken)
	}
}

type fakeSwapAdapter struct {
	name  string
	tools []agent.ToolDef
}

func (f *fakeSwapAdapter) Complete(context.Context, []agent.Message) (agent.Response, error) {
	return agent.Response{Content: f.name}, nil
}
func (f *fakeSwapAdapter) SetTools(tools []agent.ToolDef) { f.tools = tools }

func TestSwappableModelAdapterSwitchesAndKeepsTools(t *testing.T) {
	swap := newSwappableModelAdapter(nil)
	if swap.Ready() {
		t.Fatal("nil-backed adapter should not be ready")
	}
	resp, err := swap.Complete(context.Background(), nil)
	if err != nil {
		t.Fatalf("nil adapter Complete returned error: %v", err)
	}
	if !strings.Contains(resp.Content, "No AI model is configured") {
		t.Errorf("nil adapter message = %q", resp.Content)
	}

	tools := []agent.ToolDef{{Name: "memory.search"}}
	swap.SetTools(tools)

	first := &fakeSwapAdapter{name: "local"}
	swap.Swap(first)
	if !swap.Ready() {
		t.Fatal("adapter should be ready after Swap")
	}
	if len(first.tools) != 1 || first.tools[0].Name != "memory.search" {
		t.Errorf("stored tools were not forwarded on Swap: %+v", first.tools)
	}
	resp, err = swap.Complete(context.Background(), nil)
	if err != nil || resp.Content != "local" {
		t.Fatalf("Complete after swap = %+v, %v", resp, err)
	}

	second := &fakeSwapAdapter{name: "cloud"}
	swap.Swap(second)
	if len(second.tools) != 1 || second.tools[0].Name != "memory.search" {
		t.Errorf("stored tools were not forwarded to replacement adapter: %+v", second.tools)
	}
	resp, _ = swap.Complete(context.Background(), nil)
	if resp.Content != "cloud" {
		t.Errorf("Complete after second swap = %q", resp.Content)
	}
}
