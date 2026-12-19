package netutil

import "testing"

func TestHostClassification(t *testing.T) {
	cases := []struct {
		host     string
		loopback bool
		lan      bool
	}{
		{"localhost", true, false},
		{"LOCALHOST", true, false},
		{"127.0.0.1", true, false},
		{"::1", true, false},
		{"[::1]", true, false},
		{"192.168.1.10", false, true},
		{"10.0.0.5", false, true},
		{"172.16.4.2", false, true},
		{"169.254.1.1", false, true},
		{"homeassistant.local", false, true},
		{"ha.lan", false, true},
		{"box.internal", false, true},
		{"homeassistant", false, true},
		{"ha.example.com", false, false},
		{"203.0.113.5", false, false},
		{"8.8.8.8", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.host, func(t *testing.T) {
			if got := IsLoopbackHost(tc.host); got != tc.loopback {
				t.Errorf("IsLoopbackHost(%q) = %v, want %v", tc.host, got, tc.loopback)
			}
			if got := IsLANHost(tc.host); got != tc.lan {
				t.Errorf("IsLANHost(%q) = %v, want %v", tc.host, got, tc.lan)
			}
		})
	}
}
