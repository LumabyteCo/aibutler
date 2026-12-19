// Package netutil classifies hosts for credential-transport decisions.
//
// Several components send bearer tokens or prompts to a configured peer
// (Home Assistant, A2A delegation). They all need the same answer to "is this
// address local enough that plaintext HTTP is acceptable?" — keep that logic
// in one place so the policies cannot drift apart.
package netutil

import (
	"net"
	"strings"
)

// IsLoopbackHost reports whether the host resolves only to this machine.
func IsLoopbackHost(host string) bool {
	h := normalize(host)
	if h == "localhost" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// IsLANHost reports whether the host is on a private/local network:
// RFC1918, link-local, mDNS-style suffixes, or a single-label hostname (which
// only resolves on the local network anyway).
//
// Loopback is explicitly EXCLUDED so the two predicates stay disjoint and
// callers can evaluate them in either order.
func IsLANHost(host string) bool {
	if IsLoopbackHost(host) {
		return false
	}
	h := normalize(host)
	for _, suffix := range []string{".local", ".lan", ".internal", ".home"} {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	return !strings.Contains(h, ".")
}

// normalize lowercases and strips IPv6 brackets so callers can pass either
// url.Hostname() output or a bare host.
func normalize(host string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
}
