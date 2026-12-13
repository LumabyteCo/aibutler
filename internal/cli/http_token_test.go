package cli

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/vault"
)

type fakeVault struct {
	creds    map[string]vault.Credential
	stores   int
	storeErr error
}

func newFakeVault() *fakeVault { return &fakeVault{creds: map[string]vault.Credential{}} }

func (f *fakeVault) Store(_ context.Context, c vault.Credential) error {
	if f.storeErr != nil {
		return f.storeErr
	}
	f.stores++
	f.creds[c.Key] = c
	return nil
}
func (f *fakeVault) Get(_ context.Context, key string) (vault.Credential, error) {
	c, ok := f.creds[key]
	if !ok {
		return vault.Credential{}, vault.ErrNotFound
	}
	return c, nil
}
func (f *fakeVault) Delete(_ context.Context, key string) error { delete(f.creds, key); return nil }
func (f *fakeVault) List(_ context.Context) ([]string, error) {
	out := make([]string, 0, len(f.creds))
	for k := range f.creds {
		out = append(out, k)
	}
	return out, nil
}
func (f *fakeVault) Has(_ context.Context, key string) (bool, error) {
	_, ok := f.creds[key]
	return ok, nil
}
func (f *fakeVault) HealthCheck(_ context.Context) error { return nil }

func TestLocalHTTPTokenGeneratedOnceAndReused(t *testing.T) {
	v := newFakeVault()
	ctx := context.Background()

	first, err := localHTTPToken(ctx, v)
	if err != nil {
		t.Fatalf("localHTTPToken: %v", err)
	}
	if len(first) != 64 {
		t.Errorf("token length = %d, want 64 hex chars of 32 random bytes", len(first))
	}
	if v.stores != 1 {
		t.Errorf("vault stores = %d, want 1 (token must be persisted, not ephemeral)", v.stores)
	}
	second, err := localHTTPToken(ctx, v)
	if err != nil {
		t.Fatalf("second localHTTPToken: %v", err)
	}
	if second != first {
		t.Error("a second call generated a different token — existing MCP/VS Code clients would break on every restart")
	}
	if v.stores != 1 {
		t.Errorf("vault stores = %d after the second call, want still 1", v.stores)
	}
}

func TestLocalHTTPTokenStoreFailureStillReturnsToken(t *testing.T) {
	v := newFakeVault()
	v.storeErr = errors.New("keychain locked")
	token, err := localHTTPToken(context.Background(), v)
	if err != nil {
		t.Fatalf("a vault write failure should degrade to an ephemeral token, not error: %v", err)
	}
	if len(token) != 64 {
		t.Errorf("ephemeral token length = %d, want 64", len(token))
	}
}

// TestRequireLocalAuthWhenTracksConfigCreation proves the setup gate is
// dynamic: open before a configuration exists, token-required the moment the
// wizard has written one — without a restart.
func TestRequireLocalAuthWhenTracksConfigCreation(t *testing.T) {
	const token = "tok"
	configured := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := requireLocalAuthWhen(token, func() bool { return configured }, next)

	// First-run setup: no config yet, no token required.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/setup/model", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("first-run setup returned %d, want 200", rec.Code)
	}

	// The wizard has now written a config: the same endpoint must demand auth.
	// (A JSON content type is set so the request reaches the token check —
	// non-JSON POSTs are deliberately rejected earlier with 415.)
	configured = true
	noAuth := httptest.NewRequest(http.MethodPost, "/api/setup/model", nil)
	noAuth.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, noAuth)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("post-config setup without a token returned %d, want 401", rec.Code)
	}

	// With the token it works again.
	req := httptest.NewRequest(http.MethodPost, "/api/setup/model", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("post-config setup with a token returned %d, want 200", rec.Code)
	}
}
