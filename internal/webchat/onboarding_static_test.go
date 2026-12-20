package webchat

import (
	"strings"
	"testing"
)

func TestOnboardingStaticAssets(t *testing.T) {
	index, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	html := string(index)
	for _, want := range []string{
		`id="onboarding"`,
		`id="onboarding-model-title"`,
		`id="onboarding-provider"`,
		`id="onboarding-api-key"`,
		`id="onboarding-defaults"`,
		`id="onboarding-ready"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing onboarding marker %q", want)
		}
	}

	jsRaw, err := staticFS.ReadFile("static/chat.js")
	if err != nil {
		t.Fatalf("read chat.js: %v", err)
	}
	js := string(jsRaw)
	for _, want := range []string{
		"/api/setup/status",
		"/api/setup/model",
		"/api/setup/complete",
		"initOnboarding",
		"renderOnboardingDefaults",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("chat.js missing onboarding symbol %q", want)
		}
	}

	css, err := staticFS.ReadFile("static/style.css")
	if err != nil {
		t.Fatalf("read style.css: %v", err)
	}
	if !strings.Contains(string(css), ".onboarding-overlay[hidden]{display:none}") {
		t.Error("style.css must hide the onboarding overlay when [hidden]")
	}
}
