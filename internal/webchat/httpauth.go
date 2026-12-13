package webchat

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
)

// LocalAPITokenKey is the vault key that holds the bearer token for Butler's
// local HTTP API (MCP v2, VS Code, setup). It is generated on first run and
// never written to the config file.
const LocalAPITokenKey = "butler_http_token"

// RequireLocalAuth guards the HTTP handlers that can drive the agent or
// mutate configuration.
//
// These endpoints used to be mounted with no authentication at all, which
// made them reachable by any local process AND by any hostile web page: a
// browser can send a "simple" cross-origin POST (text/plain) to a loopback
// listener without a preflight, and the WebSocket origin check was disabled
// for loopback binds. Three independent checks close that:
//
//  1. POST requires Content-Type: application/json. A simple cross-origin
//     request cannot use that content type without a preflight, so drive-by
//     browser POSTs fail here even before the token is examined.
//  2. An Origin header, when present, must be same-host or explicitly
//     allowlisted. Non-browser clients send no Origin and are unaffected.
//  3. Authorization: Bearer <token> must match in constant time.
//
// An empty expected token fails CLOSED (503) rather than silently serving an
// unauthenticated endpoint.
func RequireLocalAuth(token string, allowedOrigins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			http.Error(w,
				"local API token is not configured — refusing to serve an unauthenticated endpoint. "+
					"Set one with: aibutler vault set "+LocalAPITokenKey+" <random-hex>",
				http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPost && !isJSONContentType(r.Header.Get("Content-Type")) {
			http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		if !originAllowed(r, allowedOrigins) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, prefix)), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="aibutler-local"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isJSONContentType reports whether the media type (ignoring parameters such
// as charset) is application/json.
func isJSONContentType(ct string) bool {
	mediaType := strings.TrimSpace(strings.SplitN(ct, ";", 2)[0])
	return strings.EqualFold(mediaType, "application/json")
}

// originAllowed reports whether a request's Origin header is same-host or
// explicitly allowlisted. A request with no Origin header is not a browser
// cross-origin request, so it proceeds to the token check.
func originAllowed(r *http.Request, allowed []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, a := range allowed {
		if a == "" {
			continue
		}
		// Accept either a full origin ("http://host:port") or a bare
		// host:port so configuration stays short.
		if strings.EqualFold(a, origin) || strings.EqualFold(a, u.Host) {
			return true
		}
	}
	return false
}
