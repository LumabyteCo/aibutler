package instance

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

const (
	// DefaultPort is the preferred WebChat port.
	DefaultPort = 3377
	// DefaultPortAttempts bounds the auto-port search.
	DefaultPortAttempts = 100
)

func normalizeBind(bind string) string {
	b := strings.TrimSpace(bind)
	if b == "" {
		return "127.0.0.1"
	}
	return b
}

// Listen binds one TCP listener on bind:port. It returns the listener and
// the actual port (useful when port == 0).
func Listen(bind string, port int) (net.Listener, int, error) {
	b := normalizeBind(bind)
	ln, err := net.Listen("tcp", net.JoinHostPort(b, strconv.Itoa(port)))
	if err != nil {
		return nil, 0, err
	}
	actual := port
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		actual = tcp.Port
	}
	return ln, actual, nil
}

// ListenAuto binds the first available port starting at preferred and
// increasing by one for up to attempts ports. The listener is kept open —
// there is no probe-and-close race.
func ListenAuto(bind string, preferred, attempts int) (net.Listener, int, error) {
	if preferred <= 0 {
		preferred = DefaultPort
	}
	if attempts <= 0 {
		attempts = DefaultPortAttempts
	}
	var lastErr error
	for p := preferred; p < preferred+attempts; p++ {
		ln, port, err := Listen(bind, p)
		if err == nil {
			return ln, port, nil
		}
		lastErr = err
	}
	return nil, 0, fmt.Errorf("instance: no free port in %d-%d: %w", preferred, preferred+attempts-1, lastErr)
}
