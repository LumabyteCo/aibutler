---
title: MCP Compatibility & ClarifyPrompt
description: AI Butler's MCP client feature matrix and ClarifyPrompt integration guide — transports, protocol 2025-11-25 tasks, resources, prompts, and upstream watching.
---

Checked against **ClarifyPrompt MCP 1.18.0** plus the unreleased **Phase 5**
(prompt habits) changes (25 tools) on 2026-12-19, and against
`@modelcontextprotocol/sdk ^1.32.2` (the server's SDK).

## Compatibility matrix

| Area | AI Butler | ClarifyPrompt | Status |
|---|---|---|---|
| Transport — stdio | yes (default) | yes (default) | ✅ |
| Transport — Streamable HTTP | yes (`transport: http`, session id, SSE, protocol header) | yes (1.11+, hardened 1.17) | ✅ |
| HTTP auth (bearer token) | `bearer_token_key` / `vault_headers` | `CLARIFYPROMPT_HTTP_TOKEN` (required off-loopback) | ✅ |
| Protocol versions | 2024-11-05, 2025-03-26, 2025-06-18, **2025-11-25** (offered first) | negotiates 2025-06-18 | ✅ |
| Tasks (2025-11-25, experimental) | task-augmented `tools/call` when the server advertises `tasks.requests.tools.call` and the tool requires it; polls `tasks/get` (honouring `pollInterval`), retrieves `tasks/result`, cancels on caller cancellation; `tasks/list`/`tasks/cancel` helpers | not used | ✅ |
| Tools: dynamic discovery | `tools/list` at connect, forwards full input schema | 25 tools | ✅ |
| Tools: pagination (`nextCursor`) | follows all pages | supported by SDK | ✅ |
| Runtime tool changes (`notifications/tools/list_changed`) | refreshes + re-registers automatically | additive releases | ✅ |
| Structured output (`structuredContent` / `outputSchema`) | falls back to structured content when text is empty | every tool has `outputSchema` | ✅ |
| Tool errors (`isError`) | surfaced as tool error | yes | ✅ |
| Resources + resource templates | `mcp.resources.list`, `.templates`, `.read` tools; pagination | `clarifyprompt://categories`, platforms/traces/packs/memory templates | ✅ |
| Elicitation (`clarify_with_user` with `elicit: true`) | advertised; **decline by default**, `accept-defaults` opt-in | falls back to raw questions on decline | ✅ (safe fallback) |
| Progress (`notifications/progress`) | wired, logged | `compose_prompt` stages | ✅ |
| Cancellation (`notifications/cancelled`) | sent when the caller's context is cancelled | aborts in-flight compose | ✅ |
| Long-running calls | per-server `call_timeout` (default 60s) | `compose_prompt` can run minutes on local models | ✅ set `call_timeout: 5m` |
| Prompts | `mcp.prompts.list` / `mcp.prompts.get` tools, pagination, `notifications/prompts/list_changed` | registers none | ✅ |
| HTTP GET SSE stream | opened after initialization for out-of-band notifications/requests; `Last-Event-ID` resumption; stops cleanly on 405 | supported | ✅ |
| MCP Apps panel (`_meta.ui`) | ignored | optional panel | ✅ text + structured output unchanged |
| A2A | A2A client/server exist separately | 1.12+ `CLARIFYPROMPT_TRANSPORT=a2a` | separate integration (not part of MCP config) |

### What changed in ClarifyPrompt (1.13 → 1.18 and Phase 5)

Every release in this range is **additive** — no tool was removed or renamed:

- **1.13–1.15** — plain-language rewrites, thinking-model handling, new
  platforms (Nano Banana etc.), portable text output. Transparent.
- **1.16** — platform currency release; `list_platforms` gains `verified_at`,
  `verification`, `verification_age_days`, `review_due`, `sources`. New
  fields, same tool.
- **1.17** — security release for the HTTP transports (Host/Origin guard,
  mandatory bearer token off-loopback, folder/URL limits). Use
  `transport: http` + `bearer_token_key` (below). stdio unaffected.
- **1.18.0** — `list_tasks` (24 tools), task profiles (`task` on
  `optimize_prompt`, `ground_prompt`, `compose_prompt`), 3d-asset profile,
  generated pack fallback, currency review automation. All optional /
  additive.
- **Phase 5 (unreleased)** — `attack_premise` (25th tool), `stretch` flag on
  optimize/ground/compose, deterministic `judge_same_family` and
  `context_pressure` warnings, `verifiability` critique dimension,
  `assumptions-first` profile, extended `agent-instructions` guidance. All
  additive; omitting the new fields preserves previous behavior.

Because AI Butler discovers tools from `tools/list` at connect and refreshes
on `notifications/tools/list_changed`, new tools and optional parameters are
available without an AI Butler release. The only ClarifyPrompt-side
"breaking" change (1.17 HTTP auth) is handled by the HTTP transport config.

## Configuring ClarifyPrompt

### stdio (default)

```yaml
configurations:
  mcp:
    servers:
      - name: clarifyprompt
        command: clarifyprompt-mcp
        env:
          LLM_API_URL: "http://localhost:11434/v1"
          LLM_MODEL: "qwen3-vl:8b"
        call_timeout: 5m            # compose_prompt can be slow on local models
        repo: LumabyteCo/clarifyprompt-mcp   # enables upstream watching
```

### Streamable HTTP (1.11+, required bearer token off-loopback per 1.17)

```yaml
configurations:
  mcp:
    servers:
      - name: clarifyprompt
        transport: http
        url: http://127.0.0.1:3000/mcp
        bearer_token_key: clarifyprompt_http_token   # vault key → Authorization: Bearer <value>
        call_timeout: 5m
        repo: LumabyteCo/clarifyprompt-mcp
```

```bash
aibutler vault set clarifyprompt_http_token "$(openssl rand -hex 32)"
CLARIFYPROMPT_TRANSPORT=streamable-http \
  CLARIFYPROMPT_HTTP_TOKEN="$(aibutler vault get clarifyprompt_http_token | tail -1)" \
  clarifyprompt-mcp
```

`vault_headers` maps a vault key to an arbitrary header if you need a
non-bearer scheme. Secrets stay in the vault — never in `env` or `headers`.

## Staying aware of ClarifyPrompt changes

Set `repo: LumabyteCo/clarifyprompt-mcp` on the server entry. AI Butler then:

1. **Registers a daily builtin** (`mcp.upstream_watch`, 09:00) when the
   scheduler runs. The first run sends a **baseline** notification (repo,
   commit, connected server version, tool count, compatibility verdict).
2. **Detects upstream changes** by comparing the recorded commit SHA and
   latest release tag with GitHub. Unchanged runs stay silent.
3. **Refreshes and diffs the live MCP surface** on change: tools, input
   properties/required fields, output schemas, resources, templates — and
   refreshes the tool registry (`tools/list_changed` is also handled live).
4. **Reports a verdict** to webchat (durable if no tab is open):
   - `COMPATIBLE` — additive change; tools refreshed automatically; no AI
     Butler update needed.
   - `NEEDS ATTENTION` — a tool/property was removed, a field became
     required, or the protocol version is unsupported.
   - A version note when the connected server reports an older version than
     the latest upstream release ("update/restart the MCP server").
5. **Saves state** in `mcp_watch_state` (migration 024) so it never repeats
   the same notification.

Run the check on demand:

```bash
aibutler mcp watch                  # all servers with a repo
aibutler mcp watch clarifyprompt    # one server
```

The watcher needs network access for the GitHub API; set a token with
`aibutler vault set github_token <token>` to raise the rate limit (3 requests
per changed repo per run). Offline mode skips it. It **does not** upgrade the
`clarifyprompt-mcp` package itself — when a new release is reported, run
`npm install -g clarifyprompt-mcp@latest` (or pull the Docker image) and
restart; tools are then picked up automatically.

## Configuration reference

| Field | Meaning |
|---|---|
| `name` | Unique server name; tools are registered as `mcp.<name>.<tool>`. |
| `command`, `args`, `env`, `vault_env` | stdio transport process and environment. |
| `transport` | `stdio` (default) or `http` (Streamable HTTP). |
| `url` | Endpoint for `transport: http`. |
| `headers` | Static headers (non-secret). |
| `vault_headers` | `vault_key → header name`; value sent verbatim. |
| `bearer_token_key` | Vault key sent as `Authorization: Bearer <value>`. |
| `call_timeout` | Per-`tools/call` timeout when the caller has none (default 60s; Go duration). |
| `repo` | GitHub `owner/name` for upstream watching. |

## Known gaps

- **Server-side tasks:** AI Butler's *client* supports MCP tasks; Butler's
  own MCP server (`aibutler mcp serve`) does not yet expose task-augmented
  requests.
- **`resources/subscribe`** and server-initiated sampling/roots are not
  implemented. ClarifyPrompt does not need them.
- Tasks are experimental in the 2025-11-25 spec, and task-augmented calls
  are only issued when a server marks the tool required; servers that do
  not advertise the capability are called normally.
