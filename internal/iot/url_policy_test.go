package iot

import "testing"

// TestValidateInstanceURL pins the scheme policy for the credential-bearing
// HA adapter: TLS or local plaintext is fine, plaintext to the internet is
// refused unless the operator opts in.
func TestValidateInstanceURL(t *testing.T) {
	cases := []struct {
		name          string
		raw           string
		allowInsecure bool
		wantErr       bool
		wantWarning   bool
	}{
		{name: "https to a public host", raw: "https://ha.example.com", wantErr: false, wantWarning: false},
		{name: "http loopback hostname", raw: "http://localhost:8123"},
		{name: "http loopback IPv4", raw: "http://127.0.0.1:8123"},
		{name: "http loopback IPv6", raw: "http://[::1]:8123"},
		{name: "http mDNS name warns", raw: "http://homeassistant.local:8123", wantWarning: true},
		{name: "http RFC1918 warns", raw: "http://192.168.1.10:8123", wantWarning: true},
		{name: "http 10/8 warns", raw: "http://10.0.0.5", wantWarning: true},
		{name: "http single-label hostname warns", raw: "http://homeassistant", wantWarning: true},
		{name: "http public hostname refused", raw: "http://ha.example.com", wantErr: true},
		{name: "http public IP refused", raw: "http://203.0.113.5", wantErr: true},
		{name: "http public host allowed only with the opt-in", raw: "http://ha.example.com", allowInsecure: true, wantWarning: true},
		{name: "unsupported scheme", raw: "ftp://ha.example.com", wantErr: true},
		{name: "no host", raw: "not a url", wantErr: true},
		{name: "empty", raw: "", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			warning, err := ValidateInstanceURL(tc.raw, tc.allowInsecure)
			if tc.wantErr && err == nil {
				t.Errorf("ValidateInstanceURL(%q) accepted, want an error", tc.raw)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("ValidateInstanceURL(%q) = %v, want no error", tc.raw, err)
			}
			if tc.wantWarning && warning == "" {
				t.Errorf("ValidateInstanceURL(%q) returned no warning, want one", tc.raw)
			}
			if !tc.wantWarning && warning != "" {
				t.Errorf("ValidateInstanceURL(%q) warning = %q, want none", tc.raw, warning)
			}
		})
	}
}
