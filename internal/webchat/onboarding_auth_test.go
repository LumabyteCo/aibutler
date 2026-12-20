package webchat_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/channel"
	"github.com/LumabyteCo/aibutler/internal/webchat"
)

func requestWithSession(t *testing.T, client *http.Client, method, url, contentType, origin string, cookie *http.Cookie, bearer string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

// TestOwnAuthRoutesAcceptSessionOrBearer exercises the default-on handoff
// session together with the local API bearer token: the onboarding wizard
// and MCP/VS Code endpoints must accept either credential, reject
// unauthenticated/cross-origin/simple-POST requests, and stay behind the
// Host guard.
func TestOwnAuthRoutesAcceptSessionOrBearer(t *testing.T) {
	const handoff = "handoff-code-onboarding"
	const apiToken = "api-bearer-token-onboarding"
	a := webchat.New(webchat.Config{
		Port:         18240,
		BindAddress:  "127.0.0.1",
		AutoPort:     true,
		InstanceID:   "inst-onboarding",
		HandoffToken: handoff,
	})
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})
	a.MountOwnAuthHandler("/api/setup/", webchat.RequireLocalAuthOrSession(apiToken, nil, ok))
	a.MountOwnAuthHandler("/mcp/v2", webchat.RequireLocalAuth(apiToken, nil, ok))
	if err := a.Start(context.Background(), func(context.Context, channel.Envelope) error { return nil }); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Stop(ctx)
	})
	base := fmt.Sprintf("http://127.0.0.1:%d", a.Port())
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// Unauthenticated setup/MCP requests are rejected.
	for _, path := range []string{"/api/setup/status", "/mcp/v2"} {
		resp := requestWithSession(t, client, http.MethodGet, base+path, "", "", nil, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s without auth = %d, want 401", path, resp.StatusCode)
		}
	}

	// Exchange the handoff code for the session cookie.
	resp := requestWithSession(t, client, http.MethodGet, base+"/auth/handoff?code="+handoff, "", "", nil, "")
	resp.Body.Close()
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "aibutler_session" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("handoff did not set session cookie")
	}

	// Cookie session works on the onboarding API (GET + same-origin JSON POST).
	resp = requestWithSession(t, client, http.MethodGet, base+"/api/setup/status", "", "", session, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET setup with session = %d, want 200", resp.StatusCode)
	}
	resp = requestWithSession(t, client, http.MethodPost, base+"/api/setup/model", "application/json", base, session, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("POST setup with session = %d, want 200", resp.StatusCode)
	}

	// Cookie + cross-origin / non-JSON POST are rejected (CSRF defenses).
	resp = requestWithSession(t, client, http.MethodPost, base+"/api/setup/model", "application/json", "http://evil.example", session, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin setup POST with session = %d, want 403", resp.StatusCode)
	}
	resp = requestWithSession(t, client, http.MethodPost, base+"/api/setup/model", "text/plain", base, session, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("simple POST setup with session = %d, want 415", resp.StatusCode)
	}

	// Bearer token works without a cookie on own-auth routes.
	resp = requestWithSession(t, client, http.MethodGet, base+"/api/setup/status", "", "", nil, apiToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET setup with bearer = %d, want 200", resp.StatusCode)
	}
	resp = requestWithSession(t, client, http.MethodPost, base+"/api/setup/model", "application/json", "", nil, apiToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("POST setup with bearer = %d, want 200", resp.StatusCode)
	}
	resp = requestWithSession(t, client, http.MethodPost, base+"/api/setup/model", "application/json", "", nil, "wrong")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("POST setup with wrong bearer = %d, want 401", resp.StatusCode)
	}
	resp = requestWithSession(t, client, http.MethodGet, base+"/mcp/v2", "", "", nil, apiToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET mcp/v2 with bearer = %d, want 200", resp.StatusCode)
	}

	// Non-API UI routes still require the browser session cookie.
	resp = requestWithSession(t, client, http.MethodGet, base+"/api/history", "", "", nil, apiToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("GET /api/history with bearer but no session = %d, want 401", resp.StatusCode)
	}

	// Host guard wraps own-auth routes too.
	req, err := http.NewRequest(http.MethodGet, base+"/api/setup/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "attacker.example"
	req.Header.Set("Authorization", "Bearer "+apiToken)
	badHost, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	badHost.Body.Close()
	if badHost.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("bad Host on API route = %d, want 421", badHost.StatusCode)
	}
}
