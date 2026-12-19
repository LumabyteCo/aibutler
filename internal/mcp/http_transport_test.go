package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/mcp"
)

// clarifypromptHTTP is a minimal Streamable HTTP MCP server double:
// JSON responses for initialize/tools/list, an SSE stream for tools/call
// (progress notification + final response), and session/protocol headers.
func clarifypromptHTTP(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.Header.Get("Authorization"))
		mu.Unlock()

		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusOK)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}

		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sess-1")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","serverInfo":{"name":"clarifyprompt","version":"1.18.0"},"capabilities":{"tools":{},"resources":{}}}}`, req.ID)
		case "notifications/initialized":
			if r.Header.Get("Mcp-Session-Id") != "sess-1" {
				t.Errorf("initialized: missing session header")
			}
			if r.Header.Get("MCP-Protocol-Version") != "2025-06-18" {
				t.Errorf("initialized: MCP-Protocol-Version = %q", r.Header.Get("MCP-Protocol-Version"))
			}
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "sess-1" {
				t.Errorf("tools/list: missing session header")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"compose_prompt","description":"compile","inputSchema":{"type":"object"}}]}}`, req.ID)
		case "tools/call":
			var p struct {
				Meta struct {
					ProgressToken json.RawMessage `json:"progressToken"`
				} `json:"_meta"`
			}
			_ = json.Unmarshal(req.Params, &p)
			token := "1"
			if len(p.Meta.ProgressToken) > 0 {
				token = string(p.Meta.ProgressToken)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Mcp-Session-Id", "sess-1")
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":%s,\"progress\":1,\"total\":2,\"message\":\"stage 1\"}}\n\n", token)
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"optimized!\"}],\"structuredContent\":{\"ok\":true}}}\n\n", req.ID)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"method not found"}}`, req.ID)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestHTTPTransportConnectCallProgressClose(t *testing.T) {
	srv, seen := clarifypromptHTTP(t)

	client := mcp.NewClient()
	progress := make(chan mcp.ProgressParams, 4)
	client.SetProgressHandler(func(_ string, p mcp.ProgressParams) {
		progress <- p
	})

	cfg := mcp.ServerConfig{
		Name:        "clarifyprompt",
		Transport:   "http",
		URL:         srv.URL,
		Headers:     map[string]string{"Authorization": "Bearer secret"},
		CallTimeout: 10 * time.Second,
	}
	if err := client.Connect(context.Background(), cfg); err != nil {
		t.Fatalf("Connect over HTTP: %v", err)
	}

	info, proto, err := client.ServerInfo("clarifyprompt")
	if err != nil || info.Name != "clarifyprompt" || info.Version != "1.18.0" || proto != "2025-06-18" {
		t.Fatalf("ServerInfo = %+v proto=%q err=%v", info, proto, err)
	}
	tools, _ := client.Tools("clarifyprompt")
	if len(tools) != 1 || tools[0].Name != "compose_prompt" {
		t.Fatalf("tools = %+v", tools)
	}

	res, err := client.Call(context.Background(), "clarifyprompt", "compose_prompt", json.RawMessage(`{"prompt":"x"}`))
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if got := res.AgentText(); got != "optimized!" {
		t.Errorf("AgentText = %q", got)
	}
	select {
	case p := <-progress:
		if p.Progress != 1 || p.Total != 2 || p.Message != "stage 1" {
			t.Errorf("progress = %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("progress notification from SSE stream was not dispatched")
	}

	if err := client.Disconnect("clarifyprompt"); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	var sawDelete bool
	for _, s := range *seen {
		if strings.HasPrefix(s, "DELETE ") {
			sawDelete = true
		}
	}
	if !sawDelete {
		t.Errorf("Close did not DELETE the session; calls=%v", *seen)
	}
}

func TestHTTPTransportRejectsBadEndpoint(t *testing.T) {
	if _, err := mcp.NewHTTPTransport("ftp://example.com/mcp", nil, nil); err == nil {
		t.Error("expected an error for a non-http endpoint")
	}
	if _, err := mcp.NewHTTPTransport("", nil, nil); err == nil {
		t.Error("expected an error for an empty endpoint")
	}
}
