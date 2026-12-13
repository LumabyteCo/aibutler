package webchat

import "testing"

// TestWSAcceptOptionsNoLongerSkipsOriginOnLoopback pins the policy change:
// loopback binds used to set InsecureSkipVerify, which accepted ANY origin.
func TestWSAcceptOptionsNoLongerSkipsOriginOnLoopback(t *testing.T) {
	for _, bind := range []string{"localhost", "127.0.0.1", "::1"} {
		a := New(Config{BindAddress: bind})
		opts := a.wsAcceptOptions()
		if opts.InsecureSkipVerify {
			t.Errorf("bind %q: InsecureSkipVerify is still set — any web page could drive the agent over WebSocket", bind)
		}
		if len(opts.OriginPatterns) == 0 {
			t.Errorf("bind %q: no origin patterns configured", bind)
		}
	}

	a := New(Config{BindAddress: "0.0.0.0"})
	opts := a.wsAcceptOptions()
	if opts.InsecureSkipVerify {
		t.Error("non-loopback bind must not skip origin verification")
	}
	if len(opts.OriginPatterns) != 0 {
		t.Errorf("non-loopback bind should keep nhooyr's default same-host check, got patterns %v", opts.OriginPatterns)
	}
}

func TestWSAcceptOptionsIncludesConfiguredOrigins(t *testing.T) {
	a := New(Config{BindAddress: "localhost", AllowedOrigins: []string{"localhost:5173"}})
	found := false
	for _, p := range a.wsAcceptOptions().OriginPatterns {
		if p == "localhost:5173" {
			found = true
		}
	}
	if !found {
		t.Errorf("configured AllowedOrigins were not applied: %v", a.wsAcceptOptions().OriginPatterns)
	}
}
