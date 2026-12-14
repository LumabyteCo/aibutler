package webchat

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRequireLocalAuth walks the three checks independently. The
// loopback-listener threat model is a hostile web page, so the cross-origin
// cases matter as much as the token cases.
func TestRequireLocalAuth(t *testing.T) {
	const token = "test-token-0123456789abcdef"
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("reached"))
	})

	cases := []struct {
		name        string
		token       string
		auth        string
		contentType string
		origin      string
		method      string
		host        string
		allowed     []string
		wantStatus  int
	}{
		{name: "valid token and JSON", token: token, auth: "Bearer " + token, contentType: "application/json", wantStatus: http.StatusOK},
		{name: "JSON with charset", token: token, auth: "Bearer " + token, contentType: "application/json; charset=utf-8", wantStatus: http.StatusOK},
		{name: "no token configured fails closed", token: "", auth: "Bearer " + token, contentType: "application/json", wantStatus: http.StatusServiceUnavailable},
		{name: "missing authorization", token: token, contentType: "application/json", wantStatus: http.StatusUnauthorized},
		{name: "wrong token", token: token, auth: "Bearer nope", contentType: "application/json", wantStatus: http.StatusUnauthorized},
		{name: "token without Bearer prefix", token: token, auth: token, contentType: "application/json", wantStatus: http.StatusUnauthorized},
		{name: "simple cross-origin content type is rejected before auth", token: token, auth: "Bearer " + token, contentType: "text/plain", wantStatus: http.StatusUnsupportedMediaType},
		{name: "form post is rejected", token: token, auth: "Bearer " + token, contentType: "application/x-www-form-urlencoded", wantStatus: http.StatusUnsupportedMediaType},
		{name: "hostile origin is rejected", token: token, auth: "Bearer " + token, contentType: "application/json", origin: "http://evil.example", host: "localhost:3377", wantStatus: http.StatusForbidden},
		{name: "same-host origin is allowed", token: token, auth: "Bearer " + token, contentType: "application/json", origin: "http://localhost:3377", host: "localhost:3377", wantStatus: http.StatusOK},
		{name: "explicitly allowlisted origin", token: token, auth: "Bearer " + token, contentType: "application/json", origin: "http://localhost:5173", host: "localhost:3377", allowed: []string{"localhost:5173"}, wantStatus: http.StatusOK},
		{name: "allowlisted full origin URL", token: token, auth: "Bearer " + token, contentType: "application/json", origin: "http://localhost:5173", host: "localhost:3377", allowed: []string{"http://localhost:5173"}, wantStatus: http.StatusOK},
		{name: "origin with no host is rejected", token: token, auth: "Bearer " + token, contentType: "application/json", origin: "null", host: "localhost:3377", wantStatus: http.StatusForbidden},
		{name: "GET needs no content type", token: token, auth: "Bearer " + token, method: http.MethodGet, wantStatus: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			method := tc.method
			if method == "" {
				method = http.MethodPost
			}
			host := tc.host
			if host == "" {
				host = "localhost:3377"
			}
			r := httptest.NewRequest(method, "http://"+host+"/mcp/v2", nil)
			r.Host = host
			if tc.auth != "" {
				r.Header.Set("Authorization", tc.auth)
			}
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			RequireLocalAuth(tc.token, tc.allowed, ok).ServeHTTP(rec, r)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
