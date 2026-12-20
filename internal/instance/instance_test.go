package instance

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStateRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	st := &State{
		Version:       "0.8.0",
		InstanceID:    "inst-1",
		PID:           os.Getpid(),
		Bind:          "127.0.0.1",
		Port:          3377,
		URL:           BaseURL("127.0.0.1", 3377),
		HandoffToken:  "tok-1",
		StartedAt:     time.Now().UTC().Truncate(time.Second),
		OllamaURL:     "http://127.0.0.1:11434",
		OllamaPID:     4242,
		OllamaManaged: true,
	}
	if err := WriteState(dir, st); err != nil {
		t.Fatalf("WriteState: %v", err)
	}
	fi, err := os.Stat(StatePath(dir))
	if err != nil {
		t.Fatalf("stat state: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0600 {
		t.Errorf("state mode = %04o, want 0600", perm)
	}
	got, err := ReadState(dir)
	if err != nil {
		t.Fatalf("ReadState: %v", err)
	}
	if got.InstanceID != st.InstanceID || got.Port != st.Port || got.HandoffToken != st.HandoffToken ||
		got.OllamaURL != st.OllamaURL || got.OllamaPID != st.OllamaPID || got.OllamaManaged != st.OllamaManaged {
		t.Errorf("state round-trip mismatch: %+v", got)
	}
	if got.URL != "http://127.0.0.1:3377" {
		t.Errorf("URL = %q", got.URL)
	}
	wantHandoff := "http://127.0.0.1:3377/auth/handoff?code=tok-1"
	if got := HandoffURL(st); got != wantHandoff {
		t.Errorf("HandoffURL = %q, want %q", got, wantHandoff)
	}
	if err := RemoveState(dir); err != nil {
		t.Fatalf("RemoveState: %v", err)
	}
	if _, err := ReadState(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadState after remove = %v, want ErrNotExist", err)
	}
}

func TestBaseURLWildcardBindUsesLoopback(t *testing.T) {
	for _, bind := range []string{"", "localhost", "0.0.0.0", "::"} {
		if got := BaseURL(bind, 3377); got != "http://127.0.0.1:3377" {
			t.Errorf("BaseURL(%q) = %q", bind, got)
		}
	}
	if got := BaseURL("::1", 3377); got != "http://[::1]:3377" {
		t.Errorf("BaseURL(::1) = %q", got)
	}
	// HandoffURL without a token still returns a valid base URL.
	if got := HandoffURL(&State{URL: "http://127.0.0.1:3377"}); got != "http://127.0.0.1:3377/" {
		t.Errorf("HandoffURL no token = %q", got)
	}
}

func TestLockExcludesAndRecoversStale(t *testing.T) {
	dir := t.TempDir()
	lock, err := AcquireLock(dir)
	if err != nil {
		t.Fatalf("AcquireLock: %v", err)
	}
	if _, err := AcquireLock(dir); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("second AcquireLock err = %v, want ErrAlreadyRunning", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	lock2, err := AcquireLock(dir)
	if err != nil {
		t.Fatalf("re-acquire: %v", err)
	}
	_ = lock2.Release()

	// Stale lock from a dead PID is removed and re-acquired.
	if err := os.WriteFile(LockPath(dir), []byte("2147483647\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lock3, err := AcquireLock(dir)
	if err != nil {
		t.Fatalf("AcquireLock over stale lock: %v", err)
	}
	_ = lock3.Release()
}

func TestListenAutoPicksNextFreePort(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	occupiedPort := occupied.Addr().(*net.TCPAddr).Port

	ln, port, err := ListenAuto("127.0.0.1", occupiedPort, 20)
	if err != nil {
		t.Fatalf("ListenAuto: %v", err)
	}
	defer ln.Close()
	if port == occupiedPort {
		t.Fatalf("ListenAuto returned occupied port %d", port)
	}
	if port < occupiedPort || port >= occupiedPort+20 {
		t.Errorf("port = %d, want in [%d,%d)", port, occupiedPort, occupiedPort+20)
	}
	if _, _, err := ListenAuto("127.0.0.1", occupiedPort, 1); err == nil {
		t.Error("expected error when the only candidate port is busy")
	}
}

func TestCheckHealthIdentityAndWait(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set(InstanceHeader, "expected-id")
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Server starts unhealthy, then recovers on the third request.
	if err := WaitForHealth(context.Background(), srv.URL, "expected-id", 3*time.Second, 10*time.Millisecond); err != nil {
		t.Fatalf("WaitForHealth: %v", err)
	}
	if err := CheckHealth(context.Background(), srv.URL, "expected-id", time.Second); err != nil {
		t.Errorf("CheckHealth matching id: %v", err)
	}
	if err := CheckHealth(context.Background(), srv.URL, "other-id", time.Second); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Errorf("CheckHealth wrong id err = %v, want identity mismatch", err)
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("unexpected file")
	}
}
