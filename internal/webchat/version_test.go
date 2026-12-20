package webchat

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIndexRendersConfiguredVersion(t *testing.T) {
	a := New(Config{Version: "9.9.9"})
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	a.handleIndex(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "v9.9.9") {
		t.Error("index page does not render the configured version")
	}
	for _, stale := range []string{"v0.1.0", "{{VERSION}}"} {
		if strings.Contains(body, stale) {
			t.Errorf("index page still contains %q", stale)
		}
	}
}

func TestIndexRendersFallbackVersion(t *testing.T) {
	a := New(Config{})
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	a.handleIndex(rec, req)
	if !strings.Contains(rec.Body.String(), "v0.0.0-dev") {
		t.Error("index page missing dev fallback version")
	}
}
