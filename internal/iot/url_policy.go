package iot

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/LumabyteCo/aibutler/internal/netutil"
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
	case netutil.IsLoopbackHost(host):
		return "", nil
	case netutil.IsLANHost(host):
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
