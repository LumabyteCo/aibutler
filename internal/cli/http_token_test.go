package cli

import (
	"context"
	"errors"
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
