package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/mcp"
	"github.com/LumabyteCo/aibutler/internal/tool"
)

// TestCallTaskAugmentedRequiredTool: a 2025-11-25 server that declares
// tasks.requests.tools.call and marks the tool taskSupport=required must get
// a task-augmented tools/call; Call polls tasks/get and fetches tasks/result.
func TestCallTaskAugmentedRequiredTool(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-11-25",
		ServerInfo:      mcp.ServerInfo{Name: "tasky", Version: "1.0"},
		Capabilities: mcp.ServerCapabilities{
			Tasks: &mcp.TasksCapability{
				Requests: &mcp.TasksRequests{Tools: &mcp.ToolsTaskRequests{Call: &mcp.EmptyCapability{}}},
			},
		},
	})
	toolsResult := rawJSON(t, mcp.ToolListResult{Tools: []mcp.ToolInfo{{
		Name:        "long_tool",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Execution:   &mcp.ToolExecution{TaskSupport: "required"},
	}}})
	created := rawJSON(t, mcp.CreateTaskResult{Task: mcp.Task{
		TaskID: "task-1", Status: mcp.TaskStatusWorking, PollInterval: 10,
		CreatedAt: "2025-11-25T10:30:00Z", LastUpdatedAt: "2025-11-25T10:30:00Z",
	}})
	working := rawJSON(t, mcp.Task{TaskID: "task-1", Status: mcp.TaskStatusWorking, PollInterval: 10})
	completed := rawJSON(t, mcp.Task{TaskID: "task-1", Status: mcp.TaskStatusCompleted, PollInterval: 10})
	result := rawJSON(t, mcp.ToolCallResult{Content: []mcp.ContentBlock{{Type: "text", Text: "task done"}}})

	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: toolsResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: created},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: working},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: completed},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: result},
	)
	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "tasky", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	res, err := client.Call(context.Background(), "tasky", "long_tool", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if res.AgentText() != "task done" {
		t.Errorf("result = %q", res.AgentText())
	}

	var methods []string
	sawTaskParam := false
	for _, c := range tr.Calls() {
		methods = append(methods, c.Method)
		if c.Method == "tools/call" {
			b, _ := json.Marshal(c.Params)
			if strings.Contains(string(b), `"task"`) && strings.Contains(string(b), `"ttl"`) {
				sawTaskParam = true
			}
		}
	}
	if !sawTaskParam {
		t.Error("tools/call was not task-augmented")
	}
	joined := strings.Join(methods, ",")
	for _, want := range []string{"tools/call", "tasks/get", "tasks/result"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected %s in request sequence %s", want, joined)
		}
	}
}

// TestCallTaskNotAugmentedWhenNotRequired: tools without taskSupport=required
// are called normally even when the server supports tasks.
func TestCallTaskNotAugmentedWhenNotRequired(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-11-25",
		ServerInfo:      mcp.ServerInfo{Name: "tasky", Version: "1.0"},
		Capabilities: mcp.ServerCapabilities{
			Tasks: &mcp.TasksCapability{Requests: &mcp.TasksRequests{Tools: &mcp.ToolsTaskRequests{Call: &mcp.EmptyCapability{}}}},
		},
	})
	toolsResult := rawJSON(t, mcp.ToolListResult{Tools: []mcp.ToolInfo{{
		Name: "quick", InputSchema: json.RawMessage(`{"type":"object"}`),
	}}})
	normal := rawJSON(t, mcp.ToolCallResult{Content: []mcp.ContentBlock{{Type: "text", Text: "ok"}}})
	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: toolsResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: normal},
	)
	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "tasky", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := client.Call(context.Background(), "tasky", "quick", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Call: %v", err)
	}
	for _, c := range tr.Calls() {
		if c.Method == "tools/call" {
			b, _ := json.Marshal(c.Params)
			if strings.Contains(string(b), `"task"`) {
				t.Errorf("non-required tool was task-augmented: %s", b)
			}
		}
	}
}

// TestCallTaskCancelsOnContextCancel: when the caller gives up while a task
// is running, the client sends tasks/cancel and returns ctx.Err.
func TestCallTaskCancelsOnContextCancel(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-11-25",
		ServerInfo:      mcp.ServerInfo{Name: "tasky", Version: "1.0"},
		Capabilities: mcp.ServerCapabilities{
			Tasks: &mcp.TasksCapability{Requests: &mcp.TasksRequests{Tools: &mcp.ToolsTaskRequests{Call: &mcp.EmptyCapability{}}}},
		},
	})
	toolsResult := rawJSON(t, mcp.ToolListResult{Tools: []mcp.ToolInfo{{
		Name: "slow", InputSchema: json.RawMessage(`{"type":"object"}`),
		Execution: &mcp.ToolExecution{TaskSupport: "required"},
	}}})
	created := rawJSON(t, mcp.CreateTaskResult{Task: mcp.Task{
		TaskID: "task-cancel", Status: mcp.TaskStatusWorking, PollInterval: 60000,
	}})
	cancelled := rawJSON(t, mcp.Task{TaskID: "task-cancel", Status: mcp.TaskStatusCancelled})
	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: toolsResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: created},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: cancelled},
	)
	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "tasky", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, err := client.Call(ctx, "tasky", "slow", json.RawMessage(`{}`))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	sawCancel := false
	for _, c := range tr.Calls() {
		if c.Method == "tasks/cancel" {
			sawCancel = true
		}
	}
	if !sawCancel {
		t.Errorf("client did not send tasks/cancel after caller cancellation")
	}
}

// TestPromptTools exercises prompts/list pagination and prompts/get through
// the agent's tool registry.
func TestPromptTools(t *testing.T) {
	initResult := rawJSON(t, mcp.InitializeResult{
		ProtocolVersion: "2025-11-25",
		ServerInfo:      mcp.ServerInfo{Name: "prompted", Version: "1.0"},
		Capabilities:    mcp.ServerCapabilities{Prompts: &mcp.ListChangedCapability{ListChanged: true}},
	})
	toolsResult := rawJSON(t, mcp.ToolListResult{})
	page1 := rawJSON(t, mcp.PromptListResult{
		Prompts: []mcp.PromptInfo{{
			Name: "review", Description: "Code review", Arguments: []mcp.PromptArgument{{Name: "code", Required: true}},
		}},
		NextCursor: "p2",
	})
	page2 := rawJSON(t, mcp.PromptListResult{Prompts: []mcp.PromptInfo{{Name: "summarize"}}})
	get := rawJSON(t, mcp.PromptGetResult{
		Description: "Review prompt",
		Messages: []mcp.PromptMessage{
			{Role: "user", Content: mcp.ContentBlock{Type: "text", Text: "Please review"}},
			{Role: "assistant", Content: mcp.ContentBlock{Type: "text", Text: "ok"}},
		},
	})
	tr := mcp.NewInMemoryTransport(
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: initResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: toolsResult},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: page1},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: page2},
		mcp.JSONRPCResponse{JSONRPC: "2.0", Result: get},
	)
	client := mcp.NewClient()
	if err := client.ConnectWithTransport(context.Background(), "prompted", tr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	reg := tool.NewRegistry()
	mcp.RegisterMCPTools(reg, client)

	listTool, ok := reg.Get("mcp.prompts.list")
	if !ok {
		t.Fatal("mcp.prompts.list not registered")
	}
	out, err := listTool.Execute(context.Background(), `{"server":"prompted"}`)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, `"review"`) || !strings.Contains(out, `"summarize"`) {
		t.Errorf("list output = %s", out)
	}

	getTool, ok := reg.Get("mcp.prompts.get")
	if !ok {
		t.Fatal("mcp.prompts.get not registered")
	}
	out, err = getTool.Execute(context.Background(), `{"server":"prompted","name":"review","arguments":{"code":"x"}}`)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	for _, want := range []string{"Review prompt", "[user] Please review", "[assistant] ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("prompt output missing %q: %s", want, out)
		}
	}
}

// TestHTTPTransportGetEventStream: the optional GET SSE stream opened after
// initialization delivers out-of-band notifications (tools/list_changed),
// with the session and protocol headers attached.
func TestHTTPTransportGetEventStream(t *testing.T) {
	var mu sync.Mutex
	var getAccept, getSession, getProtocol string
	getHits := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			mu.Lock()
			getHits++
			hit := getHits
			getAccept = r.Header.Get("Accept")
			getSession = r.Header.Get("Mcp-Session-Id")
			getProtocol = r.Header.Get("MCP-Protocol-Version")
			mu.Unlock()
			if hit == 1 {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "id: evt-1\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\"}\n\n")
				return
			}
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusOK)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.Unmarshal(body, &req)
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sess-get")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"s","version":"1"},"capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, req.ID)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer srv.Close()

	client := mcp.NewClient()
	got := make(chan string, 1)
	client.SetNotificationHandler(func(_ string, method string, _ json.RawMessage) {
		got <- method
	})
	if err := client.Connect(context.Background(), mcp.ServerConfig{
		Name: "http", Transport: "http", URL: srv.URL,
	}); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Disconnect("http")

	select {
	case method := <-got:
		if method != "notifications/tools/list_changed" {
			t.Errorf("notification = %q", method)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no notification received on the GET SSE stream")
	}

	mu.Lock()
	defer mu.Unlock()
	if getAccept != "text/event-stream" {
		t.Errorf("GET Accept = %q", getAccept)
	}
	if getSession != "sess-get" {
		t.Errorf("GET session = %q", getSession)
	}
	if getProtocol != "2025-11-25" {
		t.Errorf("GET protocol = %q", getProtocol)
	}
}
