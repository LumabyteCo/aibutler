package webchat_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/channel"
	"github.com/LumabyteCo/aibutler/internal/webchat"
	"nhooyr.io/websocket"
)

// TestWebSocketCrossOriginHandshakeRejected is the live proof for the
// loopback origin fix: a hostile web page must not be able to open a
// WebSocket into the agent, while a same-host browser page and a non-browser
// client (no Origin header) keep working.
func TestWebSocketCrossOriginHandshakeRejected(t *testing.T) {
	cfg := webchat.DefaultConfig()
	cfg.BindAddress = "127.0.0.1"
	cfg.Port = 18121 // dedicated port, distinct from the other live tests
	a := webchat.New(cfg)

	if err := a.Start(context.Background(), func(_ context.Context, _ channel.Envelope) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	defer a.Stop(context.Background())
	time.Sleep(150 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const wsURL = "ws://127.0.0.1:18121/ws"

	// Hostile cross-origin browser handshake: must fail, ideally with 403.
	hostile := &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://evil.example"}},
	}
	conn, resp, err := websocket.Dial(ctx, wsURL, hostile)
	if err == nil {
		_ = conn.Close(websocket.StatusNormalClosure, "unexpectedly accepted")
		t.Fatal("a cross-origin browser handshake was accepted — any web page could drive the agent")
	}
	if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin handshake status = %d, want 403", resp.StatusCode)
	}

	// Same-host browser origin: still accepted.
	sameHost := &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://127.0.0.1:18121"}},
	}
	conn2, _, err := websocket.Dial(ctx, wsURL, sameHost)
	if err != nil {
		t.Fatalf("same-host origin was rejected: %v", err)
	}
	_ = conn2.Close(websocket.StatusNormalClosure, "done")

	// Non-browser client (no Origin header): still accepted.
	conn3, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("a client without an Origin header was rejected: %v", err)
	}
	_ = conn3.Close(websocket.StatusNormalClosure, "done")
}
