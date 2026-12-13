package model

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestEmbeddingOpenAINegativeIndexDoesNotPanic covers a remote-crash input:
// an OpenAI-compatible embedding endpoint returning {"index": -1}. The old
// check was only `d.Index < len(embeddings)`, so a negative index passed and
// the assignment panicked with an index out of range. Invalid entries must be
// skipped and valid ones must still land in their slots.
func TestEmbeddingOpenAINegativeIndexDoesNotPanic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"index":-1,"embedding":[0.9,0.9]},
			{"index":0,"embedding":[0.3,0.4]},
			{"index":99,"embedding":[0.8,0.8]}
		],"usage":{"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)

	e := NewEmbeddingOpenAI("key", "custom-model", 5*time.Second)
	e.baseURL = srv.URL

	vecs, err := e.EmbedBatch(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatalf("EmbedBatch returned an error for a response it should tolerate: %v", err)
	}
	if len(vecs) != 3 {
		t.Fatalf("len(vecs) = %d, want 3 (one slot per returned data entry)", len(vecs))
	}
	if len(vecs[0]) != 2 || vecs[0][0] != 0.3 || vecs[0][1] != 0.4 {
		t.Errorf("vecs[0] = %v, want the valid [0.3 0.4] entry in its own slot", vecs[0])
	}
	for i, v := range vecs[1:] {
		if v != nil {
			t.Errorf("vecs[%d] = %v, want nil for an out-of-range index", i+1, v)
		}
	}
}
