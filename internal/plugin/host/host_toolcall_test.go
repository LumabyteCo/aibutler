package host

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/capability"
)

// capsSpy records what the tool executor could learn from the context about
// the caller's grants.
type capsSpy struct {
	sawCaps         bool
	shellDenied     bool
	toolCallAllowed bool
}

func (s *capsSpy) CallTool(ctx context.Context, _, _ string) (string, error) {
	set := capability.CapsFromContext(ctx)
	s.sawCaps = set != nil
	eng := capability.NewEngine(nil)
	s.shellDenied = !eng.Check(ctx, set, capability.CheckRequest{Resource: "shell.exec"}).Allowed
	s.toolCallAllowed = eng.Check(ctx, set, capability.CheckRequest{Resource: "tool.call"}).Allowed
	return "ok", nil
}

// TestExecuteToolCallForwardsPluginCaps is the regression test for the
// plugin capability bypass: the host used to invoke the tool registry
// directly, so a plugin with only the broad "tool.call" grant could execute
// any registered tool. The host must now propagate the plugin's own grants
// so the dispatcher can re-check the specific tool's capability.
func TestExecuteToolCallForwardsPluginCaps(t *testing.T) {
	spy := &capsSpy{}
	deps := &Deps{Caps: []string{"tool.call"}, ToolCaller: spy}

	input, err := json.Marshal(ToolCallRequest{Tool: "shell.exec", Args: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	out, err := ExecuteToolCall(context.Background(), deps, input)
	if err != nil {
		t.Fatalf("ExecuteToolCall: %v", err)
	}
	var resp ToolCallResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("response is not the expected JSON shape: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("unexpected tool error: %s", resp.Error)
	}

	if !spy.sawCaps {
		t.Fatal("no capability set reached the tool executor — per-tool checks would be skipped")
	}
	if !spy.shellDenied {
		t.Error("shell.exec must be denied for a plugin holding only tool.call")
	}
	if !spy.toolCallAllowed {
		t.Error("tool.call itself must remain allowed for this plugin")
	}
}

// TestExecuteToolCallStillRequiresToolCallCapability guards the pre-existing
// broad gate so the new propagation does not accidentally replace it.
func TestExecuteToolCallStillRequiresToolCallCapability(t *testing.T) {
	deps := &Deps{Caps: []string{"shell.exec"}, ToolCaller: &capsSpy{}}
	input, _ := json.Marshal(ToolCallRequest{Tool: "shell.exec", Args: `{}`})
	out, err := ExecuteToolCall(context.Background(), deps, input)
	if err != nil {
		t.Fatalf("ExecuteToolCall: %v", err)
	}
	var resp ToolCallResponse
	_ = json.Unmarshal(out, &resp)
	if resp.Error == "" {
		t.Fatal("expected a capability denial when tool.call is not granted")
	}
}
