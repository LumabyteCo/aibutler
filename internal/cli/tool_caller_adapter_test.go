package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/capability"
	"github.com/LumabyteCo/aibutler/internal/tool"
)

type fakeCapTool struct {
	name     string
	cap      string
	executed *bool
}

func (f *fakeCapTool) Name() string        { return f.name }
func (f *fakeCapTool) Description() string { return "fake capability-gated tool" }
func (f *fakeCapTool) Schema() string      { return `{}` }
func (f *fakeCapTool) Capability() string  { return f.cap }
func (f *fakeCapTool) Execute(_ context.Context, _ string) (string, error) {
	if f.executed != nil {
		*f.executed = true
	}
	return "ran", nil
}

// TestToolCallerAdapterEnforcesPerToolCapability proves a plugin holding
// only the broad tool.call grant can no longer execute an arbitrary tool by
// name: the call now goes through the dispatcher, which re-checks the tool's
// own capability against the caller's grants (delivered via context, exactly
// as the plugin host does).
func TestToolCallerAdapterEnforcesPerToolCapability(t *testing.T) {
	executed := false
	reg := tool.NewRegistry()
	reg.Register(&fakeCapTool{name: "shell.exec", cap: "shell.exec", executed: &executed})
	dispatcher := tool.NewDispatcher(reg, capability.NewEngine(nil), nil)
	a := &toolCallerAdapter{reg: reg, dispatcherFn: func() *tool.Dispatcher { return dispatcher }}

	onlyToolCall := capability.WithCaps(context.Background(),
		capability.NewCapabilitySet([]capability.Capability{{Resource: "tool.call"}}))
	if _, err := a.CallTool(onlyToolCall, "shell.exec", `{}`); err == nil ||
		!strings.Contains(err.Error(), "capability denied") {
		t.Fatalf("expected a per-tool capability denial, got %v", err)
	}
	if executed {
		t.Fatal("the tool executed despite the caller lacking its capability")
	}

	withGrant := capability.WithCaps(context.Background(),
		capability.NewCapabilitySet([]capability.Capability{{Resource: "tool.call"}, {Resource: "shell.exec"}}))
	out, err := a.CallTool(withGrant, "shell.exec", `{}`)
	if err != nil {
		t.Fatalf("expected the granted call to succeed: %v", err)
	}
	if out != "ran" || !executed {
		t.Fatalf("out = %q, executed = %v — the granted call did not run", out, executed)
	}
}

// TestToolCallerAdapterFallbackPaths keeps the pre-existing behavior honest:
// no dispatcher configured, or a dispatcher that is not built yet (the
// plugin registry is constructed before app.Dispatcher), must still resolve
// tools instead of nil-panicking.
func TestToolCallerAdapterFallbackPaths(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Register(&fakeCapTool{name: "x", cap: ""})

	direct := &toolCallerAdapter{reg: reg}
	if _, err := direct.CallTool(context.Background(), "x", `{}`); err != nil {
		t.Fatalf("direct registry path: %v", err)
	}
	if _, err := direct.CallTool(context.Background(), "missing", `{}`); err == nil {
		t.Fatal("expected an unknown-tool error")
	}

	notBuiltYet := &toolCallerAdapter{reg: reg, dispatcherFn: func() *tool.Dispatcher { return nil }}
	if _, err := notBuiltYet.CallTool(context.Background(), "x", `{}`); err != nil {
		t.Fatalf("a nil dispatcher must fall back to the registry: %v", err)
	}
}
