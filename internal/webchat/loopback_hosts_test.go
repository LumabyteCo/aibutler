package webchat_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/channel"
	"github.com/LumabyteCo/aibutler/internal/webchat"
)

func TestLoopbackOnlyHostsGuardWithNonLoopbackBind(t *testing.T) {
	a := webchat.New(webchat.Config{
		Port:              18260,
		BindAddress:       "0.0.0.0",
		AutoPort:          true,
		InstanceID:        "inst-container",
		HandoffToken:      "container-handoff",
		LoopbackOnlyHosts: true,
	})
	if err := a.Start(context.Background(), func(context.Context, channel.Envelope) error { return nil }); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Stop(ctx)
	})
	base := fmt.Sprintf("http://127.0.0.1:%d", a.Port())

	// Loopback Host works and requires the handoff session cookie.
	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("good host without cookie = %d, want 401", resp.StatusCode)
	}
	if resp.Header.Get("X-Aibutler-Instance") != "inst-container" {
		t.Errorf("instance header = %q", resp.Header.Get("X-Aibutler-Instance"))
	}

	// Bad Host is rejected before auth even though the bind is 0.0.0.0.
	req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
	req.Host = "attacker.example"
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("bad Host = %d, want 421", resp.StatusCode)
	}

	// Handoff exchange uses a loopback Host and sets the cookie.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err = client.Get(base + "/auth/handoff?code=container-handoff")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("handoff = %d, want 303", resp.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "aibutler_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("missing session cookie")
	}
	req, _ = http.NewRequest(http.MethodGet, base+"/", nil)
	req.AddCookie(cookie)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("cookie request = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Errorf("content-type = %q", resp.Header.Get("Content-Type"))
	}
}
