package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/protocol/a2a"
)

func TestValidatePeerURL(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		hasToken bool
		wantErr  bool
	}{
		{name: "https to a public peer", raw: "https://peer.example.com", hasToken: true},
		{name: "http loopback hostname", raw: "http://localhost:9000", hasToken: true},
		{name: "http loopback IP", raw: "http://127.0.0.1:9000", hasToken: true},
		{name: "http LAN IP warns but is allowed", raw: "http://192.168.1.20:9000", hasToken: true},
		{name: "http mDNS warns but is allowed", raw: "http://butler.local:9000", hasToken: true},
		{name: "http public host with a token is refused", raw: "http://peer.example.com", hasToken: true, wantErr: true},
		{name: "http public IP with a token is refused", raw: "http://203.0.113.9:9000", hasToken: true, wantErr: true},
		{name: "http public host without a token only warns", raw: "http://peer.example.com", hasToken: false},
		{name: "unsupported scheme", raw: "ftp://peer.example.com", hasToken: true, wantErr: true},
		{name: "no host", raw: "not-a-url", hasToken: true, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePeerURL(tc.raw, tc.hasToken)
			if tc.wantErr && err == nil {
				t.Errorf("validatePeerURL(%q) accepted, want a refusal", tc.raw)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("validatePeerURL(%q) = %v, want no error", tc.raw, err)
			}
		})
	}
}

// TestDelegatePropagatesSwarmHeaders is the regression test for recursive
// delegation restarting at depth zero on every hop: the outbound client now
// forwards the depth, chain and trace ID that the inbound handler stored.
func TestDelegatePropagatesSwarmHeaders(t *testing.T) {
	var depth, chain, trace, auth, contentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		depth = r.Header.Get("X-Swarm-Depth")
		chain = r.Header.Get("X-Swarm-Agent-Chain")
		trace = r.Header.Get("X-Swarm-Trace-ID")
		auth = r.Header.Get("Authorization")
		contentType = r.Header.Get("Content-Type")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"t1","status":"completed","output":"done"}`))
	}))
	t.Cleanup(srv.Close)

	ctx := a2a.WithTraceID(context.Background(), "trace-123")
	ctx = a2a.WithSwarmDepth(ctx, 3)
	ctx = a2a.WithSwarmChain(ctx, "orchestrator,researcher")

	c := New(0)
	res, err := c.Delegate(ctx, srv.URL, "secret-token", "summarize the report")
	if err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	if res.Status != "completed" || res.Output != "done" {
		t.Errorf("unexpected result: %+v", res)
	}
	if depth != "3" {
		t.Errorf("X-Swarm-Depth = %q, want 3", depth)
	}
	if chain != "orchestrator,researcher" {
		t.Errorf("X-Swarm-Agent-Chain = %q, want the stored chain", chain)
	}
	if trace != "trace-123" {
		t.Errorf("X-Swarm-Trace-ID = %q, want trace-123", trace)
	}
	if auth != "Bearer secret-token" {
		t.Errorf("Authorization = %q", auth)
	}
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q", contentType)
	}
}

// TestDelegateWithoutSwarmContextSendsNoDepth proves a top-level call does
// not invent a depth header.
func TestDelegateWithoutSwarmContextSendsNoDepth(t *testing.T) {
	var depth, chain string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		depth = r.Header.Get("X-Swarm-Depth")
		chain = r.Header.Get("X-Swarm-Agent-Chain")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"t1","status":"completed"}`))
	}))
	t.Cleanup(srv.Close)

	c := New(0)
	if _, err := c.Delegate(context.Background(), srv.URL, "", "ping"); err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	if depth != "" || chain != "" {
		t.Errorf("a top-level delegation sent swarm headers: depth=%q chain=%q", depth, chain)
	}
}
