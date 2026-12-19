package iot

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ValidateInstanceURL applies the scheme policy for the Home Assistant
// adapter's base URL.
//
// The adapter sends a long-lived bearer token with every request, so plain
// HTTP is a credential-in-cleartext decision rather than a transport
// preference:
//   - https is always accepted.
//   - http to loopback is accepted (traffic never leaves the host).
//   - http to a LAN/private address is accepted WITH a warning: anyone on
//     that network can read the token and can tamper with the entity states
//     and names Butler classifies and acts on.
//   - http to any other host is refused unless allowInsecureHTTP is set.
func ValidateInstanceURL(raw string, allowInsecureHTTP bool) (warning string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("ha_url %q is not a valid URL: %w", raw, err)
	}
	if u.Host == "" {
		return "", fmt.Errorf("ha_url %q has no host — expected e.g. https://homeassistant.local:8123", raw)
	}

	switch strings.ToLower(u.Scheme) {
	case "https":
		return "", nil
	case "http":
		// evaluated below
	default:
		return "", fmt.Errorf("ha_url scheme %q is not supported — use https:// (or http:// on a trusted local network)", u.Scheme)
	}

	host := u.Hostname()
	switch {
	case isLoopbackHost(host):
		return "", nil
	case isLANHost(host):
		return fmt.Sprintf(
			"ha_url is plain http:// to %s — the long-lived token goes out unencrypted and responses can be tampered with by anyone on that network; prefer https:// or a TLS reverse proxy",
			host), nil
	case allowInsecureHTTP:
		return fmt.Sprintf(
			"ha_allow_insecure_http is set: the Home Assistant token is being sent to %s over UNENCRYPTED http", host), nil
	default:
		return "", fmt.Errorf(
			"ha_url uses plain http:// to non-local host %q — refusing to send the long-lived token in cleartext. "+
				"Use https://, or set configurations.iot.ha_allow_insecure_http: true to accept the risk", host)
	}
}

// isLoopbackHost reports whether the host resolves only to this machine.
func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "localhost" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// isLANHost reports whether the host is on a private/local network:
// RFC1918, link-local, mDNS-style suffixes, or a single-label hostname (which
// only resolves on the local network anyway).
func isLANHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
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
