package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"

	"github.com/LumabyteCo/aibutler/internal/vault"
	"github.com/LumabyteCo/aibutler/internal/webchat"
)

// localHTTPToken returns the bearer token for Butler's local HTTP API (MCP
// v2, VS Code, and the setup wizard once Butler is configured), generating
// and persisting it in the vault on first use.
//
// Those handlers drive the agent and mutate configuration, so they must
// never be reachable without a credential — including from a hostile web
// page POSTing to the loopback listener, which needs no network-visible
// bind. The token is never written to the config file and never logged;
// retrieve it with `aibutler vault get butler_http_token` when configuring a
// client.
func localHTTPToken(ctx context.Context, v vault.Vault) (string, error) {
	if v == nil {
		return "", fmt.Errorf("local API token: no vault available")
	}
	if cred, err := v.Get(ctx, webchat.LocalAPITokenKey); err == nil && len(cred.Value) > 0 {
		return string(cred.Value), nil
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("local API token: generate: %w", err)
	}
	token := hex.EncodeToString(raw)

	if err := v.Store(ctx, vault.Credential{Key: webchat.LocalAPITokenKey, Value: []byte(token)}); err != nil {
		// Fail closed on the endpoints (they refuse to serve without a
		// configured token) while keeping this run usable, and say exactly
		// how to make the token stable. The token itself is never logged.
		log.Printf("security: could not persist the local HTTP API token in the vault (%v); "+
			"using an ephemeral token for this run only. Set a stable one with `aibutler vault set %s <64-hex-chars>` and restart.",
			err, webchat.LocalAPITokenKey)
		return token, nil
	}

	log.Printf("security: generated a local HTTP API token (vault key %s) — MCP v2 and VS Code clients must now send 'Authorization: Bearer <token>'",
		webchat.LocalAPITokenKey)
	return token, nil
}
