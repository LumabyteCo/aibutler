package client

import (
	"fmt"
	"log"
	"net/url"
	"strings"

	"github.com/LumabyteCo/aibutler/internal/netutil"
)

// validatePeerURL enforces the transport policy for outbound A2A calls that
// carry a bearer token and a full agent prompt.
//
// HTTPS is always accepted. Plain HTTP is accepted for loopback and for LAN
// peers (with a warning: the token and prompt are visible to that segment).
// Plain HTTP to any other host is REFUSED when a token is involved — the old
// behavior was only a log line, which meant credentials could go out over
// the open internet with nothing stopping them.
func validatePeerURL(raw string, hasToken bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("a2a.client: invalid peer URL %q: %w", raw, err)
	}
	if u.Host == "" {
		return fmt.Errorf("a2a.client: peer URL %q has no host", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		// evaluated below
	default:
		return fmt.Errorf("a2a.client: unsupported peer URL scheme %q — use https://", u.Scheme)
	}

	host := u.Hostname()
	switch {
	case netutil.IsLoopbackHost(host):
		return nil
	case netutil.IsLANHost(host):
		if hasToken {
			log.Printf("WARNING: A2A delegation to %s uses unencrypted HTTP on a LAN address — the bearer token and task prompt are visible to that network", raw)
		}
		return nil
	case hasToken:
		return fmt.Errorf(
			"a2a.client: refusing to send a bearer token to %q over unencrypted HTTP — use an https:// peer (or put the peer behind a TLS reverse proxy)", raw)
	default:
		log.Printf("WARNING: A2A delegation to %s uses unencrypted HTTP — task content is visible to the network", raw)
		return nil
	}
}
