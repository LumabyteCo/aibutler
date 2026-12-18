package a2a

import "context"

// WithSwarmDepth stores the delegation depth for outbound propagation. The
// inbound handler seeds it; the outbound client reads it back so the next hop
// sees the real history instead of depth zero.
func WithSwarmDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, swarmDepthKey{}, depth)
}

// WithSwarmChain stores the agent chain for outbound propagation.
func WithSwarmChain(ctx context.Context, chain string) context.Context {
	return context.WithValue(ctx, swarmChainKey{}, chain)
}

// SwarmDepthFromContext and SwarmChainFromContext already exist in
// handler.go; this file only adds the setters so tests and callers can seed
// the same keys the handler uses.
