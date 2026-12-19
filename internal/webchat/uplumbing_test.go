package webchat_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/channel"
	"github.com/LumabyteCo/aibutler/internal/webchat"
)

func startTestAdapter(t *testing.T, cfg webchat.Config, handler channel.MessageHandler) *webchat.Adapter {
	t.Helper()
	if handler == nil {
		handler = func(context.Context, channel.Envelope) error { return nil }
	}
	a := webchat.New(cfg)
	if err := a.Start(context.Background(), handler); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Stop(ctx)
	})
	return a
}

func TestHostGuardRejectsDNSRebindingHost(t *testing.T) {
	a := startTestAdapter(t, webchat.Config{
		Port:        18210,
		BindAddress: "127.0.0.1",
		AutoPort:    true,
		InstanceID:  "inst-host",
	}, nil)
	base := fmt.Sprintf("http://127.0.0.1:%d", a.Port())

	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatalf("GET good host: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("good host status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Aibutler-Instance"); got != "inst-host" {
		t.Errorf("instance header = %q, want inst-host", got)
	}

	req, err := http.NewRequest(http.MethodGet, base+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "attacker.example"
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET bad host: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("bad host status = %d, want 421", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Aibutler-Instance"); got != "inst-host" {
		t.Errorf("instance header on bad host = %q, want inst-host", got)
	}
}

func TestHandoffSessionAuthFlow(t *testing.T) {
	a2 := webchat.New(webchat.Config{
		Port:         18230,
		BindAddress:  "127.0.0.1",
		AutoPort:     true,
		InstanceID:   "inst-auth2",
		HandoffToken: "handoff-code-123",
	})
	a2.MountHandler("/healthz", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	}))
	if err := a2.Start(context.Background(), func(context.Context, channel.Envelope) error { return nil }); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a2.Stop(ctx)
	})
	base := fmt.Sprintf("http://127.0.0.1:%d", a2.Port())
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// Unauthenticated UI and WS are rejected.
	for _, path := range []string{"/", "/ws", "/api/history"} {
		resp, err := client.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s without session = %d, want 401", path, resp.StatusCode)
		}
	}

	// Health stays open but carries instance identity.
	healthResp, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK || healthResp.Header.Get("X-Aibutler-Instance") != "inst-auth2" {
		t.Errorf("health status=%d header=%q", healthResp.StatusCode, healthResp.Header.Get("X-Aibutler-Instance"))
	}

	// Wrong code rejected.
	resp, err := client.Get(base + "/auth/handoff?code=wrong")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong handoff code status = %d, want 401", resp.StatusCode)
	}

	// Correct code exchanges for an HttpOnly SameSite=Strict cookie.
	resp, err = client.Get(base + "/auth/handoff?code=handoff-code-123")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("handoff status = %d, want 303", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Errorf("handoff Location = %q, want /", loc)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "aibutler_session" {
			session = c
		}
	}
	if session == nil || session.Value == "" {
		t.Fatal("handoff did not set aibutler_session cookie")
	}
	if !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Errorf("session cookie HttpOnly=%v SameSite=%v, want true + Strict", session.HttpOnly, session.SameSite)
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Set-Cookie")), "sameSite=lax") {
		t.Error("unexpected SameSite=Lax")
	}

	// Cookie grants access.
	req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
	req.AddCookie(session)
	uiResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET / with cookie: %v", err)
	}
	uiResp.Body.Close()
	if uiResp.StatusCode != http.StatusOK {
		t.Errorf("GET / with cookie = %d, want 200", uiResp.StatusCode)
	}

	// Wrong cookie rejected.
	req, _ = http.NewRequest(http.MethodGet, base+"/", nil)
	req.AddCookie(&http.Cookie{Name: "aibutler_session", Value: "nope"})
	badResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Errorf("GET / with wrong cookie = %d, want 401", badResp.StatusCode)
	}
}

func TestAutoPortSkipsOccupiedPort(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	busy := occupied.Addr().(*net.TCPAddr).Port

	a := startTestAdapter(t, webchat.Config{
		Port:        busy,
		BindAddress: "127.0.0.1",
		AutoPort:    true,
	}, nil)
	if a.Port() == busy || a.Port() < busy {
		t.Fatalf("AutoPort picked %d, occupied was %d", a.Port(), busy)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", a.Port()))
	if err != nil {
		t.Fatalf("GET on auto port: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}
