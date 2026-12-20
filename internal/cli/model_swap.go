package cli

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/LumabyteCo/aibutler/internal/agent"
	"github.com/LumabyteCo/aibutler/internal/memory"
	"github.com/LumabyteCo/aibutler/internal/model"
)

// swappableModelAdapter wraps the runtime model adapter so the onboarding
// wizard can switch from a local/absent model to a cloud provider without
// restarting the process. Tool definitions pushed by the factory are kept
// and replayed onto the new adapter after a swap.
type swappableModelAdapter struct {
	mu    sync.RWMutex
	inner agent.ModelAdapter
	tools []agent.ToolDef
}

func newSwappableModelAdapter(inner agent.ModelAdapter) *swappableModelAdapter {
	return &swappableModelAdapter{inner: inner}
}

func (s *swappableModelAdapter) Swap(inner agent.ModelAdapter) {
	s.mu.Lock()
	s.inner = inner
	tools := append([]agent.ToolDef(nil), s.tools...)
	s.mu.Unlock()
	if setter, ok := inner.(interface{ SetTools([]agent.ToolDef) }); ok {
		setter.SetTools(tools)
	}
}

func (s *swappableModelAdapter) Ready() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.inner != nil
}

func (s *swappableModelAdapter) SetTools(tools []agent.ToolDef) {
	s.mu.Lock()
	s.tools = append([]agent.ToolDef(nil), tools...)
	inner := s.inner
	s.mu.Unlock()
	if setter, ok := inner.(interface{ SetTools([]agent.ToolDef) }); ok {
		setter.SetTools(tools)
	}
}

func (s *swappableModelAdapter) Complete(ctx context.Context, messages []agent.Message) (agent.Response, error) {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	if inner == nil {
		return agent.Response{
			Content: "No AI model is configured yet — finish onboarding or add a cloud API key / local model in Settings.",
		}, nil
	}
	return inner.Complete(ctx, messages)
}

func (s *swappableModelAdapter) CompleteStream(ctx context.Context, messages []agent.Message) (<-chan agent.StreamEvent, error) {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	if streamer, ok := inner.(agent.StreamingModelAdapter); ok {
		return streamer.CompleteStream(ctx, messages)
	}
	ch := make(chan agent.StreamEvent, 4)
	go func() {
		defer close(ch)
		resp, err := s.Complete(ctx, messages)
		if err != nil {
			ch <- agent.StreamEvent{Type: "error", Error: err}
			return
		}
		if resp.Content != "" {
			ch <- agent.StreamEvent{Type: "text_delta", Text: resp.Content}
		}
		if resp.TokensIn != 0 || resp.TokensOut != 0 {
			ch <- agent.StreamEvent{Type: "usage", TokensIn: resp.TokensIn, TokensOut: resp.TokensOut}
		}
		ch <- agent.StreamEvent{Type: "message_stop"}
	}()
	return ch, nil
}

// buildRuntimeAdapter resolves the primary model adapter and applies the
// optional local fast-intent router. Returns nil when no provider is
// configured yet.
func buildRuntimeAdapter(app *App) (agent.ModelAdapter, string) {
	adapter, provider := resolveModelAdapter(app)
	if adapter == nil {
		return nil, ""
	}
	if localName := app.Config.Configurations.Models.Local; localName != "" && app.Config.Configurations.Models.Routing.FastIntentLocal {
		if localAdapter := resolveLocalModelAdapter(app, localName); localAdapter != nil {
			router := model.NewRouter(model.RouterConfig{
				Local:       localAdapter,
				LocalName:   "Local (" + localName + ")",
				Primary:     adapter,
				PrimaryName: provider,
			})
			adapter = router
			provider = provider + " + Local fast-intent (" + localName + ")"
		}
	}
	return adapter, provider
}

// ReloadModel re-resolves the model and embedding adapters from the current
// config + vault. Onboarding calls this after storing a provider API key or
// changing the model so chat works immediately without restarting.
func (a *App) ReloadModel() error {
	adapter, provider := buildRuntimeAdapter(a)
	if adapter == nil {
		return fmt.Errorf("no model configured")
	}
	if a.modelSwap != nil {
		a.modelSwap.Swap(adapter)
	}
	if a.HybridSearcher != nil && a.VectorStore != nil {
		if embedder, embedProvider := resolveEmbedder(a); embedder != nil {
			a.HybridSearcher.SetVectorSearch(a.VectorStore, embedder.Embed)
			if a.MemStore != nil {
				indexer := memory.NewVectorIndexer(a.VectorStore, embedder.Embed, embedProvider)
				a.MemStore.SetIndexer(indexer)
			}
		}
	}
	log.Printf("model: reloaded provider %s", provider)
	return nil
}
