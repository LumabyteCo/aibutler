package a2a

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type stubRunner struct{ called bool }

func (s *stubRunner) RunTask(_ context.Context, _ string) (string, error) {
	s.called = true
	return "done", nil
}

// TestHandleTaskRejectsNegativeDepth covers the swarm depth guard: a
// negative X-Swarm-Depth used to pass the `depth > maxDepth` comparison and
// let a caller delegate past the configured limit.
func TestHandleTaskRejectsNegativeDepth(t *testing.T) {
	runner := &stubRunner{}
	// Auth runs before the depth check; present a valid peer token.
	h := NewHandler(nil, runner, AgentCard{Name: "test-agent"}, []string{HashToken("peer-token")})

	req := httptest.NewRequest(http.MethodPost, "/a2a/tasks", strings.NewReader(`{"id":"t1","task":"do something"}`))
	req.Header.Set("Authorization", "Bearer peer-token")
	req.Header.Set("X-Swarm-Depth", "-5")
	rec := httptest.NewRecorder()
	h.handleTask(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for a negative depth (body: %s)", rec.Code, rec.Body.String())
	}
	if runner.called {
		t.Error("the task ran despite an invalid (negative) delegation depth")
	}
}

// TestHandleTaskRejectsOversizedBody covers the new bounded decode on the
// same endpoint: an oversized task must get 413 rather than being truncated
// into a valid prefix.
func TestHandleTaskRejectsOversizedBody(t *testing.T) {
	runner := &stubRunner{}
	h := NewHandler(nil, runner, AgentCard{Name: "test-agent"}, nil)

	huge := `{"id":"t1","task":"` + strings.Repeat("x", 2<<20) + `"}`
	// Auth runs before the body is read, so present a valid peer token;
	// otherwise the request is refused with 401 before the size check.
	h = NewHandler(nil, runner, AgentCard{Name: "test-agent"}, []string{HashToken("peer-token")})
	req := httptest.NewRequest(http.MethodPost, "/a2a/tasks", strings.NewReader(huge))
	req.Header.Set("Authorization", "Bearer peer-token")
	rec := httptest.NewRecorder()
	h.handleTask(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413 for an oversized task (body: %.200s)", rec.Code, rec.Body.String())
	}
	if runner.called {
		t.Error("the task ran despite an oversized body")
	}
}
