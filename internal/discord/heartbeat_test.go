package discord

import (
	"testing"
	"time"
)

// TestHeartbeatIntervalValidatesRemoteValue covers the gateway-controlled
// heartbeat_interval. A negative value used to reach time.NewTicker and
// panic the process; tiny positive values would spin the heartbeat loop.
func TestHeartbeatIntervalValidatesRemoteValue(t *testing.T) {
	const fallback = 41250 * time.Millisecond
	cases := []struct {
		name string
		ms   int
		want time.Duration
	}{
		{"negative panics ticker, must fall back", -1, fallback},
		{"large negative", -100000, fallback},
		{"zero", 0, fallback},
		{"sub-second intervals are legitimate and pass through", 5, 5 * time.Millisecond},
		{"one millisecond passes through", 1, time.Millisecond},
		{"the interval the package's own heartbeat test uses", 100, 100 * time.Millisecond},
		{"discord's documented value", 41250, 41250 * time.Millisecond},
		{"one second is allowed", 1000, time.Second},
		{"one minute", 60000, time.Minute},
		{"absurdly large", 3600000, fallback},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := heartbeatInterval(tc.ms)
			if got != tc.want {
				t.Errorf("heartbeatInterval(%d) = %v, want %v", tc.ms, got, tc.want)
			}
			if got <= 0 {
				t.Fatalf("heartbeatInterval(%d) = %v — a non-positive duration panics time.NewTicker", tc.ms, got)
			}
		})
	}
}
