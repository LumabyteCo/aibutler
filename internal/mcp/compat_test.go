package mcp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/mcp"
	"github.com/LumabyteCo/aibutler/internal/tool"
)

func rawJSON(t *testing.T, v interface{}) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestToolsListPagination: a server that splits tools across pages (the MCP
// nextCursor contract) must not lose tools after page one.
func TestToolsListPagination(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-06-18",
		ServerInfo:      mcp.ServerInfo{Name: "clarifyprompt", Version: "1.18.0"},
	})
	page1 := rawJSON(t, mcp.ToolListResult{
		Tools:      []mcp.ToolInfo{{Name: "compose_prompt"}},
		NextCursor: "page-2",
	})
	page2 := rawJSON(t, mcp.ToolListResult{
		Tools: []mcp.ToolInfo{{Name: "attack_premise"}},
	})
	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: page1},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: page2},
	)

	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "clarifyprompt", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	tools, err := client.Tools("clarifyprompt")
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 2 || tools[0].Name != "compose_prompt" || tools[1].Name != "attack_premise" {
		t.Fatalf("tools = %+v, want both pages", tools)
	}
}

// TestResourceTools exercises the ClarifyPrompt resource surface: resources,
// templates, and reading a concrete URI — all through the agent's tool
// registry.
func TestResourceTools(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-06-18",
		ServerInfo:      mcp.ServerInfo{Name: "clarifyprompt", Version: "1.18.0"},
		Capabilities: mcp.ServerCapabilities{
			Tools:     &mcp.ListChangedCapability{ListChanged: true},
			Resources: &mcp.ResourcesCapability{ListChanged: true},
		},
	})
	toolsResult := rawJSON(t, mcp.ToolListResult{Tools: []mcp.ToolInfo{{Name: "compose_prompt"}}})
	resPage1 := rawJSON(t, mcp.ResourceListResult{
		Resources:  []mcp.ResourceInfo{{URI: "clarifyprompt://categories", Name: "categories"}},
		NextCursor: "r2",
	})
	resPage2 := rawJSON(t, mcp.ResourceListResult{
		Resources: []mcp.ResourceInfo{{URI: "clarifyprompt://packs/anthropic-brand-voice", Name: "pack"}},
	})
	templates := rawJSON(t, mcp.ResourceTemplateListResult{
		ResourceTemplates: []mcp.ResourceTemplate{{
			URITemplate: "clarifyprompt://platforms/{category}/{id}",
			Name:        "platform",
		}},
	})
	read := rawJSON(t, mcp.ResourceReadResult{
		Contents: []mcp.EmbeddedResource{{
			URI: "clarifyprompt://categories", MimeType: "application/json",
			Text: `{"categories":["image","video"]}`,
		}},
	})

	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: toolsResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: resPage1},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: resPage2},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: templates},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: read},
	)

	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "clarifyprompt", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	reg := tool.NewRegistry()
	mcp.RegisterMCPTools(reg, client)

	listTool, ok := reg.Get("mcp.resources.list")
	if !ok {
		t.Fatal("mcp.resources.list not registered")
	}
	out, err := listTool.Execute(context.Background(), `{"server":"clarifyprompt"}`)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "clarifyprompt://categories") || !strings.Contains(out, "anthropic-brand-voice") {
		t.Errorf("list output missing paginated resources: %s", out)
	}

	tplTool, _ := reg.Get("mcp.resources.templates")
	out, err = tplTool.Execute(context.Background(), `{"server":"clarifyprompt"}`)
	if err != nil {
		t.Fatalf("templates: %v", err)
	}
	if !strings.Contains(out, "clarifyprompt://platforms/{category}/{id}") {
		t.Errorf("templates output = %s", out)
	}

	readTool, _ := reg.Get("mcp.resources.read")
	out, err = readTool.Execute(context.Background(), `{"server":"clarifyprompt","uri":"clarifyprompt://categories"}`)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(out, "image") {
		t.Errorf("read output = %s", out)
	}
}

// TestListChangedRefreshesTools: tools added at runtime (ClarifyPrompt adds
// tools on every release) must land in the local registry without a restart.
func TestListChangedRefreshesTools(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-06-18",
		ServerInfo:      mcp.ServerInfo{Name: "clarifyprompt", Version: "1.18.0"},
	})
	before := rawJSON(t, mcp.ToolListResult{Tools: []mcp.ToolInfo{{Name: "compose_prompt"}}})
	after := rawJSON(t, mcp.ToolListResult{Tools: []mcp.ToolInfo{{Name: "compose_prompt"}, {Name: "attack_premise"}}})
	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: before},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: after},
	)

	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "clarifyprompt", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	reg := tool.NewRegistry()
	mcp.RegisterMCPTools(reg, client)
	if _, ok := reg.Get("mcp.clarifyprompt.attack_premise"); ok {
		t.Fatal("attack_premise should not exist before refresh")
	}

	tr.InjectNotification("notifications/tools/list_changed", json.RawMessage(`{}`))

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := reg.Get("mcp.clarifyprompt.attack_premise"); ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("tools/list_changed did not refresh the registry")
}
