# Changelog

All notable changes to AI Butler will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] — 2026-04-10

### First public beta

AI Butler is a self-hosted personal AI agent with exceptional memory, any AI
model, a built-in web UI, and a 12-channel messaging interface. This is the
first public beta — the core is production-ready, several advanced features
are in beta and labeled clearly.

**Core stats:**

- **1,586 tests** passing (race-free, `go test -race -count=1`)
- **114 Go packages**
- **67 SQLite tables**, 19 migrations
- **59 internal security audit passes**, 74 findings fixed
- **0 CVEs** (`govulncheck` verified on every CI run)
- **~10 direct dependencies**, zero CGO
- **Apache 2.0** licensed with explicit patent grant

### Production-ready features

Everything in this list is tested end-to-end and ready for daily use.

**Core runtime**
- Agent loop with streaming responses, tool-call orchestration, and
  capability-gated execution
- Memory system combining FTS5 full-text search, an entity knowledge graph,
  vector embeddings, and hybrid ranking via Reciprocal Rank Fusion
- Per-project `BUTLER.md` instruction files (like `.cursorrules`)
- Three-tier config system (Settings / Configurations / Options) with the
  Butler Three Enriches pattern
- Single Go binary, zero CGO, cross-compiles to Linux/macOS/Windows/FreeBSD
  on amd64/arm64/arm/riscv64

**AI providers**
- **Anthropic Claude** — direct API integration, streaming, tool use
- **Ollama** — auto-detects running instance, uses it for both chat and
  memory embeddings; fully local option with zero cloud calls

**User interfaces**
- **Web chat** — 6-panel sidebar dashboard (Chat · Home · Memories ·
  Connected Apps · Spending · Settings). Welcome screen with 6 starter
  prompts. Live budget pill. Connection status. Mobile-responsive drawer.
  Auto/Light/Dark theme. File upload + voice upload. English + Arabic RTL.
- **Terminal REPL** — interactive streaming, slash commands, session resume
- **Dashboard API** — 16+ JSON endpoints (`/api/dashboard/*`) for stats,
  memory, agents, costs, swarm topology, capabilities, IoT, plugins,
  transactions, AI providers, audit log, registry, agent-card

**Developer tools**
- `file.read`, `file.write`, `file.edit`, `file.list`, `file.search` —
  workspace-bounded with path enforcement
- `shell.exec` — allowlisted commands, sandboxed via `unshare` (Linux)
  or `sandbox-exec` (macOS)
- `git.status`, `git.diff`, `git.commit`, `git.log`, `git.branch`,
  `git.pr_create` — wrapping the real git CLI

**Operations**
- **Scheduler** — natural language → cron, delivered to any channel,
  persistent across restarts
- **Cost tracking** — per-model, per-session, live dashboard, alerts
- **MCP client** — auto-connects to external MCP servers on boot
- **Vault** — credential storage in OS keyring (Keychain, GNOME Keyring,
  Windows Credential Manager) with age-encryption fallback
- **Capability engine** — per-tool grants + tamper-evident audit trail
- **Integrity checker** — `aibutler integrity` runs SQLite `PRAGMA
  integrity_check` + migration validation + orphan row detection

**Deployment**
- Docker + Docker Compose (standalone, `+ ollama`, `+ full stack`)
- Kubernetes via Helm chart (`deploy/helm/`)
- systemd service (`deploy/systemd/`)
- Raspberry Pi (ARM64) — first-class target

### Beta features — code complete, needs real-world validation

All of these compile, pass unit tests, and work in isolation. We're
asking the community to help validate them end-to-end with real
credentials, real third-party services, and real usage.

**Messaging channels (10 beta)**
- Telegram (Bot API with long polling + webhook mode)
- Slack (Bolt SDK with Socket Mode)
- Discord (Gateway)
- WhatsApp (Meta Cloud API)
- Microsoft Teams (Bot Framework)
- Google Chat (Cards v2)
- LINE (Messaging API with Flex Messages)
- IRC
- Custom webhook (HTTP)
- Nostr (NIP-04 direct messages)

**AI providers (5 beta)**
- OpenAI GPT + Azure OpenAI
- Google Gemini
- xAI Grok
- LM Studio / vLLM / Groq / DeepSeek (OpenAI-compatible)

**Advanced**
- Multi-agent **swarm orchestration** — engine works, first cookbook
  example coming in v0.2
- Full **Google A2A v2 protocol** — handler is spec-compliant, formal
  conformance suite pending
- **MCP server mode** — expose Butler's tools to other MCP clients
  (Claude Desktop, etc.)
- **WASM plugin sandbox** via [Extism](https://extism.org) — runtime
  ready, sample plugins coming in v0.2
- **OIDC SSO** (Auth0, Okta, Keycloak, Authelia, ZITADEL)
- **FIDO2 / WebAuthn** hardware security keys
- **TOTP 2FA** (RFC 6238, any authenticator app)
- **RBAC** with admin/user/viewer/agent roles
- **LAN mode** with mDNS discovery + PIN pairing
- **Subprocess bridges** for wrapping CLI tools as first-class Butler tools
- **Smart home via Home Assistant** — tool surface + PIN safety gating
  ready, HA adapter in final wiring
- **Whisper STT** (local binary or cloud API)
- **Piper TTS** (local, CPU-only)

### Roadmap for v0.2

- Hosted playground at `demo.aibutler.dev` (rate-limited, Haiku-only,
  read-only sandbox)
- Smart home: working Home Assistant adapter out of the box
- Plugin marketplace with sample plugins
- Multi-agent swarm cookbook with real-world delegation examples
- Voice TUI mode (terminal mic capture + playback)
- Image generation adapters (Flux, Stable Diffusion, DALL-E)
- ElevenLabs TTS adapter
- Internet access mode with autocert TLS + password + TOTP
- PWA (installable web app)
- Homebrew formula
- SLSA Level 3 provenance + cosign binary signing
- 14-language i18n
- External third-party security audit

### Installation

```bash
# Build from source (recommended)
git clone https://github.com/LumabyteCo/aibutler.git
cd aibutler && CGO_ENABLED=0 go build -o aibutler .

# Or download the release binary for your platform
curl -sSL https://github.com/LumabyteCo/aibutler/releases/download/v0.1.0/aibutler_0.1.0_Linux_x86_64.tar.gz | tar xz
sudo mv aibutler /usr/local/bin/

# Or Docker
docker pull ghcr.io/lumabyteco/aibutler:v0.1.0
```

### Quick start

```bash
./aibutler vault set anthropic_api_key sk-ant-...
./aibutler run
# Open http://localhost:3377
```

Full walkthrough with screenshots: [docs.aibutler.dev/getting-started/quick-start/](https://docs.aibutler.dev/getting-started/quick-start/)

### Breaking changes

None — this is the initial release.

### Acknowledgements

AI Butler is built on the shoulders of:

- [Go 1.26+](https://go.dev)
- [ncruces/go-sqlite3](https://github.com/ncruces/go-sqlite3) — pure Go
  SQLite with FTS5 support (no CGO)
- [Extism](https://extism.org) — WASM plugin runtime
- [nhooyr.io/websocket](https://github.com/coder/websocket) — production
  WebSocket library
- [Starlight](https://starlight.astro.build) + [Astro](https://astro.build)
  for the documentation site
- Every MCP server in the ecosystem
- Every A2A-compatible agent project

### Contributors

This release was built by [LumaByte Co](https://lumabyte.co). Community
contributions welcome — see [CONTRIBUTING.md](CONTRIBUTING.md) for the full
guide on how to push beta features to `ready`, write sample plugins, test
channels, and help shape the roadmap.

---

## [0.2.1] — 2026-05-06

Patch release. No product behaviour changes — CI / test infrastructure
fixes plus one dependency bump caught while shipping v0.2.0.

### Fixed

- **Test infrastructure: pinned in-memory SQLite to a single connection**
  (`db.SetMaxOpenConns(1)`) in mission and supervisor tests. The
  `database/sql` connection pool was handing fresh empty `:memory:`
  databases to runtime poll goroutines under `-race` + heavy parallel
  CI load, causing "no such table" flakes that masquerade as test
  timeouts. Locally the Go scheduler hid the bug; on Linux CI it
  surfaced reliably. (74c3610, 1ca121b)

### Dependencies

- Bumped `github.com/pelletier/go-toml/v2` from 2.3.0 to 2.3.1
  (Dependabot, PR #2).

### Other

- Enabled Dependency Graph + vulnerability alerts on the repo. Future
  Dependabot PRs no longer fail the `Dependency Review` Action.

---

## [0.2.0] — 2026-05-05

### Native OS scripting (Tier 2)

The biggest theme of this release. Agents can now drive macOS apps via
AppleScript, Linux desktops via D-Bus, and continue to drive Windows
via PowerShell — all through one cross-OS dispatcher.

- **AppleScript executor** (`shell.applescript`) — `osascript -e` wrapper
  with allowlist + timeout + output cap. Allowlist supports both
  bare verb (`tell`) and target-app patterns (`tell:Mail`,
  `tell:Music*`, `tell:*`).
- **macOS Shortcuts runner** (`shell.shortcuts`) — invokes named
  Apple Shortcuts with optional stdin input.
- **D-Bus client** (`shell.dbus`) — Linux method-call client with
  4-part `service:path:interface:method` allowlist patterns and
  wildcards. Pure Go via `github.com/godbus/dbus/v5`, no CGO.
- **Cross-OS dispatcher** (`shell.script`) — agent provides per-OS
  payloads (`{"darwin": {...}, "linux": {...}, "windows": {...}}`);
  the dispatcher routes by `runtime.GOOS`.
- **Out-of-box default allowlists** — opt-in via
  `Configurations.Security.Shell.UseDefaultAllowlist` for system
  notifications, MPRIS media controls, common AppleScript verbs.

### Mission engine

A new orchestration runtime for long-running goals. Persistent,
inspectable, controllable.

- **Mission state machine** — `created → planned → running ⇄ waiting_user
  → completed/failed/cancelled` with strict transition enforcement.
- **Persistence** — three new SQLite tables (`missions`,
  `mission_steps`, `mission_events`) added by migration 021. Missions
  survive process restart.
- **Manager API + tools** — `mission.create`, `mission.list`,
  `mission.get`, `mission.events`, `mission.interrupt`
  (pause/resume/cancel).
- **Reliable bus delivery** — new `PublishReliable` /
  `SubscribeReliable` alongside the existing best-effort pair.
  Bounded retry, ack-on-receipt, sentinel error types
  (`ErrNoSubscribers` / `ErrAckTimeout` / `ErrAllNacked`).
- **Supervisor + Worker agents** — Supervisor drives a planned mission
  to completion by dispatching plan steps to Workers via the reliable
  bus and aggregating results. External-state recheck between steps
  picks up pause/cancel from `mission.interrupt`.
- **`aibutler mode mission`** — runtime polls for planned missions
  and spawns supervisor + worker pairs (concurrent missions capped
  at 4 by default).
- **LLM-backed task executor** — wraps the existing agent loop. Each
  step runs through the configured model adapter with the tool
  dispatcher and a per-step budget cap (default $0.50).
- **Mission dashboard backend** — read-only HTTP endpoints under
  `/api/dashboard/missions`: list, detail (with steps + events),
  events stream, stats summary.

See [docs/agents/MISSIONS.md](docs/agents/MISSIONS.md) for the full
lifecycle, bus protocol, and tool reference.

### Vision and multimodal

- **Vision-capable model adapters** — new `agent.Image` type plumbed
  through the OpenAI-compatible adapter (Ollama vision, GPT-4o,
  LM Studio, vLLM) AND the Anthropic Claude adapter. Supports both
  base64 and URL sources. Validated end-to-end against `qwen3-vl:8b`
  on Ollama (synthetic 400×400 PNG → correct colour + shape
  identification in 7.7s).

### Computer-use primitives

Building blocks for the on-your-computer assistant story.

- **Clipboard tool** — `clipboard.read` / `clipboard.write`.
  Cross-platform via `pbcopy`/`pbpaste` (macOS), `wl-clipboard` or
  `xclip` (Linux), `clip.exe` + `Get-Clipboard` (Windows). Privacy:
  read records byte-count only, never content.
- **`wait.until` primitive** — block until one of `file_exists`,
  `process_running`, `port_open`, `http_ready`, or `duration` is
  satisfied. Per-attempt timeout, bounded poll interval, ctx
  cancellation honoured.
- **`cost.forecast` tool** — pre-action USD/token estimate for a
  planned model call. Pluggable pricing table with starter Anthropic
  prices and free-local prefix detection (ollama, lmstudio, vllm,
  llamacpp).
- **macOS permission wizard** — `permissions.check` probes Automation
  (System Events, Finder) and Screen Recording, returns deep-links to
  the relevant System Settings panel for any denied entries.
- **Just-in-time credential broker** — `vault.request` issues stored
  credentials to agents on demand with audit trail. Default-deny
  posture; explicit auto-approval list per credential
  (`Configurations.Vault.Request.AutoApprovedKeys`).
- **Action recording** — fine-grained per-call audit log (new
  `actions` SQLite table from migration 020) for AppleScript, D-Bus,
  Shortcuts, PowerShell, clipboard. Credential patterns
  auto-redacted in both payload and result fields before storage.

### Other

- Worker dispatch ack now happens on receipt rather than after
  executor completion — supervisor's reliable-publish budget no
  longer needs to cover the worst-case worker runtime.
- AppleScript and D-Bus executors emit one Action row per call when a
  recorder is attached; payload auto-redacted via the audit pipeline.
- `godbus/dbus/v5` promoted from indirect to direct dependency.

### Schema migrations

- **020** — `actions` table (action recording)
- **021** — `missions`, `mission_steps`, `mission_events` tables

Upgrade path verified: 19 → 20 → 21 with clean rollback at each step.

### Scoped follow-ups (intentionally not in v0.2)

The mission engine architecture supports several capabilities that are
not yet wired into the v0.2 supervisor:

- **Replanning on step failure** — today a failed step fails the
  whole mission; substituting a different worker or adjusting inputs
  is a follow-up.
- **Mid-mission user-confirmation prompts** — `mission.interrupt
  action=pause` is the manual equivalent today.
- **Parallel step dispatch** — the supervisor walks steps sequentially
  even when `depends_on` would allow concurrency.
- **Manager tier** — the 3-level supervisor → manager → worker
  hierarchy ships as 2-level (supervisor → worker) in v0.2.

The 5-tier automation framework (Tier 0 native API, Tier 1 MCP,
Tier 2 native scripting, Tier 3 accessibility, Tier 4 vision + input)
ships Tiers 0-2 in v0.2; Tier 3 (accessibility tree) and Tier 4
(vision-driven mouse/keyboard) are v0.3+ work.

---

## [Unreleased]

Changes in `main` that haven't been released yet will be tracked here.

---

## [0.9.0] — 2026-12-20 — One-Command Setup: signed installer, onboarding, service & Docker

### Added

- **Optional Docker Compose bundle (`aibutler up --docker`).** Generates a self-contained `docker/docker-compose.yml` (published `ghcr.io/lumabyteco/aibutler:<version>` image, loopback `127.0.0.1:<port>:3377` mapping, persistent `/data` volume, `restart: unless-stopped`), passes a per-run instance ID/handoff token and a persisted `0600` vault passphrase via environment interpolation (never in the Compose file), waits for instance-verified `/healthz`, writes Docker metadata into `instance.json`, and makes `aibutler status`/`stop` work (`stop` runs `docker compose down`). Container env `AIBUTLER_WEB_BIND`/`AIBUTLER_LOCAL_AUTH`/`AIBUTLER_LOOPBACK_HOSTS_ONLY` (plus `AIBUTLER_VAULT_PASSPHRASE` file-vault selection) keep handoff auth, Host guard, and encrypted key persistence working behind the loopback Docker port. Dockerfile accepts `VERSION`/cross-build args and defaults to `0.0.0.0` + local auth; release workflow now builds, pushes, and keyless-cosign-signs multi-arch (`linux/amd64`, `linux/arm64`) images on release tags. Adds compose/flow/env/vault/Host-guard tests and `.dockerignore`.
- **User-level service auto-start + verified self-update.** New `aibutler service install [--no-start]|uninstall|status|start|stop|restart` writes a per-user systemd `--user` unit (Linux), LaunchAgent plist (macOS), or logon Scheduled Task wrapper (Windows), enables login startup, and starts it unless already running — never sudo/admin. New `aibutler update [--check] [--force] [--version vX.Y.Z]` resolves the latest (or requested) release, verifies the cosign keyless signature on `checksums.txt` pinned to `release.yml@refs/tags/<tag>`, verifies archive SHA-256, checks the new binary with `version`, and atomically replaces the executable with a private backup + rollback if verification fails; uses pinned cosign v3.1.7 fallback with SHA-256 verification. New packages `internal/service`, `internal/selfupdate` and tests.
- **Signed releases + verified `get.aibutler.dev` installers.** The release workflow now signs `checksums.txt` with keyless cosign (`checksums.txt.sigstore.json`, certificate identity bound to `release.yml@refs/tags/<tag>` with GitHub OIDC issuer), verifies the signature before upload, and generates SLSA build provenance attestations for archives, SBOMs, checksums, and the signature bundle via `actions/attest-build-provenance`. `workflow_dispatch` re-runs are rejected unless dispatched from the release tag ref. Added shell and PowerShell installers (`website/public/install.sh`, `install.ps1`; Vercel host-specific root redirect on `get.aibutler.dev`) that resolve the latest release (or `AIBUTLER_VERSION`), verify the cosign signature, verify the archive SHA-256, install to a user-local directory with no sudo/admin (refusing system dirs), and run `aibutler up`. If cosign is absent, the installers fetch pinned cosign v3.1.7 and verify hard-coded SHA-256 hashes; unsigned releases fail closed. Adds installer flow/tamper/signature/static, Vercel config, and release workflow tests.
- **Browser onboarding + live model setup.** The WebChat UI now opens a first-run onboarding overlay when `settings.onboarding_completed` is false: it shows live model status (local Ollama `/api/tags` probe or cloud key presence, refreshed periodically), optional Anthropic/OpenAI API-key entry stored in the credential vault (`anthropic_api_key`/`openai_api_key`), a conservative-defaults summary, and a single “Start using AI Butler” action. `POST /api/setup/model` reloads the live model adapter without restarting; `POST /api/setup/complete` fills empty settings with safe defaults (WebChat only, `l1` autonomy, `allowlist` shell mode — preserving user values), writes config atomically (`0600`) with `settings.onboarding_completed: true`, and closes mutating setup endpoints (`410 Gone`, persisted across launches). The status API never exposes API keys. Adds setup, static-asset, and model-swap tests.
- **Local auth is on by default for every loopback launch.** `aibutler run`/`start` now generate a per-run handoff token when `AIBUTLER_HANDOFF_TOKEN` is unset (same as `up`), write it to `0600` `instance.json`, print the `/auth/handoff?code=…` link, and protect WebChat, `/ws`, `/upload`, `/api/history`, and dashboard routes with the `HttpOnly; SameSite=Strict` session cookie. `/api/setup/`, `/api/vscode/`, and `/mcp/v2` accept either the session cookie or the vault-backed bearer token, enforce JSON content-type + same-origin checks, and remain behind the Host guard. Non-loopback binds keep their existing auth middleware. Adds default-token, session/bearer route, CSRF/origin, and Host-guard tests.
- **Automatic user-level Ollama install for clean machines.** When Ollama is not reachable and no binary/runtime exists, `aibutler up` downloads the current official release asset for the platform from GitHub (`ollama-darwin.tgz`, `ollama-linux-{amd64,arm64}.tar.zst`, `ollama-windows-{amd64,arm64}.zip`), verifies SHA-256 against the release's `sha256sum.txt`, safely extracts it to `<dataDir>/runtime/ollama/<version>/` (0700, no sudo, no downloaded scripts; path-traversal and symlink-escape checks), reuses it on later runs, and starts it on a free loopback port. Download progress is shown; `AIBUTLER_NO_OLLAMA_DOWNLOAD=1` disables downloading; failures degrade to the warning + launchable UI path. Adds `internal/localmodels/install.go` + tests.
- **Local model provisioning for `aibutler up`.** On a fresh data dir, `up` detects and reuses an existing Ollama or starts a user-level loopback `ollama serve` on a free port (never modifying shared daemons; stopped only when managed by `up`), then selects from a filtered fallback catalog sourced from ollama.com/search (local, tools-capable, ≤4 GB: `qwen3.5:2b-q8_0`, `qwen3:4b`, `llama3.2:3b`, `lfm3:1.7b-q8_0`, `qwen3:1.7b`, `qwen2.5:3b`; embeddings ≤1 GB: `nomic-embed-text:v1.5`, `embeddinggemma-2:270m-q8_0-text`, `mxbai-embed-large`, `all-minilm:l6-v2`). Already-installed catalog models with matching manifest-SHA pins are used first; pull failures/digest drift fall through to the next candidate, with an explicitly warned unpinned fallback if every pin drifted, and any installed non-embedding model as last resort. If no model can be prepared, `up` warns and still launches the UI. Supports `--model` / `--no-models`, streaming pull progress, graceful embedding-less startup, and writes a minimal `0600` config only when missing. Existing configs are left untouched. New packages `internal/localmodels` + config bootstrap writer.
- **`aibutler up` foundation — port/instance/browser plumbing with secure local handoff.** New commands `aibutler up [--port auto|N] [--no-open]`, `status`, `stop`, and `doctor`: `up` starts a detached child if no healthy instance exists, binds the first free port starting at 3377 (bind-first, no probe/bind race), waits for instance-identity-verified health, prints and opens the browser handoff link. Adds single-instance lock + `0600` `instance.json` state in the data dir, `X-Aibutler-Instance` response identity, Host-header validation (DNS-rebinding guard), and a per-run `/auth/handoff` code exchanged for an `HttpOnly; SameSite=Strict` session cookie protecting WebChat/`/ws`/mounted dashboard/setup routes. `stop` only terminates a PID whose lock/identity matches. Design: [docs/cli/AIBUTLER-UP.md](docs/cli/AIBUTLER-UP.md).

### Changed

- **Setup wizard authentication is now credential-based at all times.** `/api/setup/` is no longer open before a config exists; the browser reaches it with the authenticated local session cookie from the handoff link, and CLI/API clients use the local bearer token. The onboarding wizard's conservative defaults and `onboarding_completed` flag persist in config.
- **One-command Quick Start, refreshed v0.9.0 screenshots, and docs truth pass.** Retook all 15 quick-start/dashboard/web-chat screenshots against the final v0.9.0 UI (plus new onboarding screenshot), rewrote the Quick Start around the signed installer + `aibutler up` onboarding, and updated WebChat/Docker/installation docs to match actual behavior (handoff auth, local-cost framing, `aibutler service`, `aibutler update`, `aibutler up --docker`, verified installs).
- **Local models no longer look like a bill.** The header cost pill stays hidden until a paid cloud API model is actually used; the Home tile says "Runs locally / On-device — no API charges" for local-only usage; the Spending panel frames local-only tokens as what they *would have cost on a hosted API* (Claude Sonnet reference rates from the existing estimator, clearly labelled) while showing $0 locally, and marks each local model row "Local · no API charge". `/api/dashboard/costs` now groups by provider and returns per-entry `provider`, `local`, `cloud_equivalent_usd`, plus `totals` (`api_cost_usd`, `local_tokens`, `local_cloud_equivalent_usd`, `has_local`, `has_paid`).

### Fixed

- **Release version injection now works in release and Docker builds.** `internal/cli.Version` was a `const`, so `-ldflags -X github.com/LumabyteCo/aibutler/internal/cli.Version=...` (used by GoReleaser and the Dockerfile) was silently ignored; it is now a `var` (source bumped to `0.9.0`). Tests assert the version is overridable at link time.
- **`hidden` elements actually hide.** A global `[hidden]{display:none!important}` rule stops component display rules (e.g. `.pill{display:inline-flex}`) from showing the unused API cost pill as `—` on local-only runs; `#messages:empty` no longer steals half the welcome screen, so all six starter cards fit.
- **WebChat footer and Settings now show the running version.** Both were hard-coded to `v0.1.0`; the server now renders the binary's `Version` (with an `0.0.0-dev` fallback) into the page.
---

## [0.8.0] — 2026-12-19 — Connected Agents: MCP 2025-11-25, ClarifyPrompt watch & offline voice

### Added

- **MCP 2025-11-25: tasks, prompts, and the HTTP GET SSE stream.** The client now offers protocol `2025-11-25` (negotiating down to older versions) and supports experimental tasks: when a server advertises `tasks.requests.tools.call` and a tool requires `execution.taskSupport: required`, `tools/call` is task-augmented, polled via `tasks/get` (honouring `pollInterval`), retrieved via `tasks/result`, and cancelled via `tasks/cancel` if the caller gives up. Added `prompts/list` / `prompts/get` (paginated, exposed as `mcp.prompts.list` / `mcp.prompts.get`, with `notifications/prompts/list_changed` logging). The Streamable HTTP transport opens the optional server→client GET SSE stream after initialization for out-of-band notifications and requests, resuming with `Last-Event-ID`, and stops quietly when a server answers 405.
- **MCP client: Streamable HTTP transport, resources, pagination, live refresh.** The MCP client now speaks Streamable HTTP (`transport: http`, `Mcp-Session-Id`, SSE responses, `MCP-Protocol-Version`, bearer token via `bearer_token_key` / `vault_headers`) alongside stdio; follows `nextCursor` pagination for tools/resources/templates; re-registers tools when a server sends `notifications/tools/list_changed`; sends `notifications/cancelled` when a call's context is cancelled; supports a per-server `call_timeout` (ClarifyPrompt's `compose_prompt` can take minutes); and exposes `mcp.resources.list`, `mcp.resources.templates`, and `mcp.resources.read` tools so resource-capable servers (ClarifyPrompt categories, platform configs, packs, memory facts) are usable by the agent.
- **MCP upstream watch — ClarifyPrompt stays on the radar.** Set `repo: LumabyteCo/clarifyprompt-mcp` on an MCP server to register a daily builtin (`mcp.upstream_watch`) and `aibutler mcp watch`. On the first run it records a baseline and reports once; on later runs it compares the latest commit/release, refreshes and snapshots the live tool/resource surface, diffs it (added/removed tools, input property/required changes, output schemas, resources, templates), flags a server that reports an older version than upstream, saves state in `mcp_watch_state` (migration 024), and notifies webchat (durable when no tab is open) with `COMPATIBLE` or `NEEDS ATTENTION`. It detects and reports upstream changes and refreshes tools automatically; it does not upgrade the server package itself. See [docs/mcp/COMPATIBILITY.md](docs/mcp/COMPATIBILITY.md).
- **Durable webchat notifications.** When a scheduled result cannot be broadcast (no webchat tab open), the scheduler queues it in the `notifications` table; the next webchat connection receives up to 10 queued messages and marks them delivered. Migration 023. Prevents briefings/routine safety notes from vanishing when the browser is closed.
- **Docs count guard in CI.** `scripts/check-doc-counts.sh` compares tests, packages, SQLite tables, migrations, and direct dependencies in the README against the tree and fails the lint job on drift (it immediately caught the voice package addition).
- **External-audit readiness package.** `docs/security/AUDIT-READINESS.md` records scope, trust boundaries, controls, evidence (govulncheck, gosec with high-severity triage, race suite, SBOMs), known gaps, and suggested audit workstreams. The independent audit itself remains planned for v1.0.
- **Offline voice (wake word + local STT/TTS).** A new voice channel runs `wake word → command capture → local STT → normal agent/hybrid router → system TTS → playback`. Audio never leaves the machine: the wake detector requires `stt_provider: local` or `command` and refuses cloud providers. Providers: OpenAI-compatible local endpoints (whisper.cpp server, faster-whisper) and local commands (whisper.cpp, Python whisper) for STT; macOS `say`, Linux `espeak-ng`, and Windows SAPI for TTS. Wake matching is fuzzy because small models mishear "Butler" as "Buggler". Opt in with `active_channels: [voice]`, `voice.wake_enabled: true`, and a local STT provider. See [docs/voice/OVERVIEW.md](docs/voice/OVERVIEW.md).
- **`aibutler voice mic-test`** records a short microphone sample, reports the speech gate, and transcribes it — the permissioned hardware check. (This host has no audio input device; the command reports that honestly.)
- **Voice CLI diagnostics.** `aibutler voice test <audio>` transcribes a file with the configured local STT, `voice simulate <audio>` transcribes and checks the wake phrase without a microphone, and `voice speak <text>` renders WAV (system TTS) with optional playback.
- **`voice.stt_env`** — extra environment for the local STT command (e.g. `PYTHONPATH` when Butler's `HOME` differs from the Python install, or a model cache path).
- **Scheduled runs deliver their outcome.** Briefings and routines used to execute and record history but never send the result anywhere. A scheduler notifier now delivers the run's output (or failure) to the schedule's channel; webchat broadcasts to open tabs because its account IDs are connection-scoped.
- **Scheduled safety policy: notify-with-skip.** Unattended routines never store or replay a PIN. Comfort steps complete, safety steps are skipped, and the delivered summary names the steps that need the user's PIN — instead of failing silently or persisting a credential that a database leak would turn into door access. Documented in `docs/smart-home/OVERVIEW.md`.
- **Tag-driven release workflow.** Pushing a `v*` tag now runs goreleaser v2 with syft SBOM generation on GitHub Actions (`.github/workflows/release.yml`). Releases are created as drafts for review, matching the existing process; `workflow_dispatch` can re-run an existing tag.

### Changed

- **`shell.exec` default policy is tighter.** `env` is removed from the default allowlist — `env sh -c ...` delegated execution straight past the first-command check (`printenv` remains for reading variables). The validator now also rejects `find -exec`/`-execdir`/`-ok`/`-okdir`/`-delete` and **all redirections**, which a first-command allowlist cannot see (output is captured and returned; use `file.write` to create files). Behavior change for anyone relying on those constructs.
- **JXA is disabled by default.** `shell.applescript` with `language: JavaScript` returns an error unless `configurations.security.applescript.allow_jxa: true`. The allowlist is an AppleScript first-word/`tell`-target check and could not confine JXA — a script starting with the allowlisted word `get` could run arbitrary JavaScript via `Application('Terminal').doScript(...)`. Enabling JXA means accepting full code execution.
- **PowerShell chaining detection is quote-aware and now covers unquoted `(`.** `ls (Start-Process calc)` is rejected: the nested command runs while the argument is evaluated, and the old filter only caught `$(`/`@(`. Quoted paths such as `"C:\Program Files (x86)"` are no longer false positives. `$(...)` is still rejected inside **double** quotes because PowerShell expands it there, but is allowed inside single quotes.
- **Home Assistant URL scheme policy.** `ha_url` must be HTTPS for non-local hosts: the adapter sends a long-lived bearer token with every request. Loopback HTTP is allowed, LAN HTTP is allowed with a startup warning, and public HTTP is refused at startup unless `configurations.iot.ha_allow_insecure_http: true`.
- **Local HTTP API endpoints now require authentication.** `/mcp/v2` and `/api/vscode/` require `Authorization: Bearer <token>` (vault key `butler_http_token`, generated on first run) and `Content-Type: application/json`, and reject cross-origin browser origins. `/api/setup/` requires the same token once a configuration exists; first-run setup stays open until the wizard writes a config, and closes from that moment without a restart. **Client action required:** set `aibutler.apiToken` in the VS Code extension to the value of `aibutler vault get butler_http_token`, and send the same header from any MCP HTTP client. Loopback WebSocket connections now enforce an origin allowlist instead of accepting any origin — same-host browser pages and non-browser clients (no `Origin` header) are unaffected.
- **Plugin tool calls go through the capability dispatcher.** A plugin granted only `tool.call` can no longer execute arbitrary registered tools: the host forwards the plugin's own manifest capabilities and the dispatcher re-checks each tool's capability, hooks and confirmation rules. Plugins that relied on calling tools outside their manifest will now be denied — declare those capabilities in the manifest.
- **Swarm and custom agent modes are selectable.** `aibutler mode swarm` now persists `swarm` (multi execution + the `agent.swarm` orchestration tool) and `aibutler mode custom` persists `custom` (role routing from `configurations.agents.custom_roles` or DB roles). Both print a restart reminder because their runtime is built at startup. Previously the CLI downgraded both to `single` while config validation accepted them.
- **Home Assistant adapter resilience.** Requests now retry transient failures (network errors, 408/429/5xx) with 250ms/500ms backoff, honor `Retry-After`, and use a warm connection pool. Replays are idempotency-aware: `toggle` is never retried after an ambiguous failure (it would flip twice); `turn_on`/`turn_off`/`lock`/`unlock`/`set_*` are. 401/403/404 errors now explain the fix (rotate the token, refresh the registry).
- **Website and documentation source now lives in this repository.** The `website/` directory (Astro 7.5.2 / Starlight 0.43.3) is the source of truth for aibutler.dev and docs.aibutler.dev, with CI running `npm ci && npm run build`; MCP docs updated for ClarifyPrompt v1.18 and the 2025-11-25 protocol features, the configuration docs renamed to **The Three Tiers** with a permanent redirect from `/config/three-enriches/`, and security/FAQ pages aligned with the actual shell, TLS, and backup behavior. See [docs/RELEASING.md](docs/RELEASING.md).
- **Dependencies updated.** `filippo.io/age` 1.4.0, `github.com/chromedp/chromedp` 0.24.8, `github.com/ncruces/go-sqlite3` 0.39.0, and `mvdan.cc/sh/v3` 3.15.0 (Dependabot).

### Fixed

- **Scheduler no longer replays stale missed runs on startup.** Recovery and the tick loop fired the first missed occurrence after the last recorded run regardless of age, so seven May reminders ran on a December boot. A missed occurrence older than one hour is now recorded as `skipped` (which also advances the schedule so the next recovery/tick does not retry it) and the schedule resumes at its next normal slot. Cron expressions that yield no real date are ignored instead of treated as due.
- **README no longer claims `shell.exec` is OS-sandboxed.** The `unshare`/`sandbox-exec` wrappers exist in the tree but have no caller; the security section now describes what actually runs (first-command allowlist + argument guards on an in-process interpreter) and says to treat grants as user-level access. Also documents the HA transport policy, the authorized-entity invariant and the 4 MiB response cap in `docs/smart-home/OVERVIEW.md`.
- **Home Assistant commands can no longer be retargeted after their safety check.** Service params were merged over `entity_id`, so `params.entity_id` could name a different device than the one the capability/tier/PIN check approved — a tier-2 cover command could operate a PIN-gated garage cover (or any entity upgraded to tier 3 via `tierPolicy`) in the same domain. A mismatched `params.entity_id` is now refused before anything is sent, and the authorized entity is re-asserted after merging. Alarm `code` and climate `temperature` forwarding are unchanged. Each regression test was watched failing on the unfixed code.
- **Home Assistant success responses are size-capped.** `/api/states` and other success bodies decoded with no limit (only error bodies were capped at 512 B), so a compromised or spoofed instance could exhaust memory. Bodies are now capped at 4 MiB with an explicit overflow error and decoded strictly.
- **A malicious embedding endpoint can no longer crash the process.** A negative `index` in an OpenAI-compatible embedding response caused an index-out-of-range panic; both bounds are now checked.
- **A malicious Discord gateway can no longer crash the process.** A negative `heartbeat_interval` reached `time.NewTicker` and panicked. Non-positive and absurdly large values fall back to 41.25s; small positive intervals are untouched.
- **`voice.transcribe` format is no longer a path-traversal primitive.** The free-form `format` string was joined into the STT temp path (`input."+format`), letting `x/../../name` write attacker-controlled bytes outside the temp dir. Formats are now allowlisted and the joined path must stay inside the temp dir.
- **Screenshot timeout actually kills the capture process.** The per-OS capture builders closed over the parent context instead of the timeout context, so a hung `screencapture`/`grim`/PowerShell capture was never killed by the configured timeout.
- **Scheduled runs persist agent state.** The scheduler passed the schedule ID as the session ID without creating the `sessions` row, so every state checkpoint failed with `FOREIGN KEY constraint failed` and runs were missing from history. The row is now created (scope `schedule`) before dispatch.
- **A run is never stuck in "running".** If the agent row is missing, `schedule_runs.agent_id`'s foreign key rejected the completion update and the run stayed `running` forever. Recording now drops the agent link (with a log line) and keeps the real outcome.
- **A single NULL `skills` row no longer stops the scheduler.** The scan converted NULL to string, which failed the whole tick — one migrated/edited row blocked every schedule. Both scan paths now tolerate NULL (live-verified: the recovered tick ran the affected job and persisted its agent state).

### Security

- **Shell, AppleScript/JXA, PowerShell, and Home Assistant transport policies tightened.** `env` is removed from the default shell allowlist; `find -exec`/`-delete` and redirections are rejected; JXA is disabled unless `configurations.security.applescript.allow_jxa` is true; the PowerShell chaining guard is quote-aware; Home Assistant URLs are validated at startup (HTTPS required off-local unless `configurations.iot.ha_allow_insecure_http: true`), and the README no longer claims `shell.exec` is OS-sandboxed.
- **Strict bounded JSON decoding and shared host policy.** New `internal/jsonio` rejects oversized request bodies and trailing data (HTTP 413 on oversize) across model clients, MCP server v2, A2A, dashboard, and editor mutation handlers; `internal/netutil` shares loopback/LAN host classification for Home Assistant and A2A; A2A refuses plain-HTTP peer URLs carrying a bearer token off loopback/LAN, and adds swarm-context/depth guards.

---

## [0.7.1] — 2026-10-24 — Security & CLI Truth

### Security

- **Go 1.27.3 upgrade** — clears the four reachable stdlib CVEs that had the weekly govulncheck failing since 2026-10-12: GO-2026-6809 (crypto/x509), GO-2026-6617 / GO-2026-6613 / GO-2026-6612 (net/http), all fixed in the 1.26.9+/1.27 line. `govulncheck` on Go 1.27.3 reports zero vulnerabilities.
- **Dependency refresh** (via `go mod tidy` on 1.27): chromedp 0.15.1, ncruces/go-sqlite3 0.35.1, pelletier/go-toml v2.4.0, golang.org/x/crypto 0.53.0. Direct dependency count corrected to 12.

### Changed

- Toolchain and `go` directive: 1.26.2/1.26.6 → **1.27.3**; Docker builder image → `golang:1.27-alpine`; docs and README badge updated to "Go 1.27+".
- Source reformatted with Go 1.27's corrected `gofmt` alignment (whitespace only; no behavior change).
- Go 1.27's `encoding/json` v2 backing is now in effect (error text may differ; marshal/unmarshal behavior preserved by the stdlib contract).
- CI now fails on unformatted Go files (`gofmt` gate). The weekly Security workflow opens or updates a tracking issue when a scheduled scan fails, so a red scan can't sit unnoticed for weeks.
- Release artifacts now carry **one CycloneDX SBOM per archive**. The previous single `aibutler_<version>_sbom.cdx.json` was actually SPDX content covering only one archive; duplicate document names also made goreleaser fail the v0.7.1 upload.

### Fixed

- **`aibutler mode` now actually persists the switch.** It previously printed "Agent mode switched to: …" and changed only the in-memory config; the next command read the old value. Every accepted mode now writes `config.yaml` before reporting success — and the edit is surgical: comments, ordering, and unknown keys in the file are preserved (a whole-file rewrite would silently drop them).
- **`aibutler mode multi` is available.** `auto` has resolved to multi (parallel tool execution) at runtime for several releases, but the CLI still claimed multi was unavailable and downgraded it to single. Multi is now accepted explicitly; `swarm` and `custom` still downgrade (runtime wiring unfinished) with an honest "not available yet" message instead of "not available in v0.1".
- **Docs truth pass:** `docs/agents/AGENT-MODES.md` and `docs/cli/CLI-REFERENCE.md` now match shipped behavior — auto→multi and multi available. (The long-form roadmap stays local-only by convention.)

## [0.7.0] — 2026-10-05 — Fast Intents & Routines

The house now obeys in one word, offline. This release completes the
smart-home loop begun in 0.6.0: a hybrid local/cloud router makes device
commands fast and internet-independent, and routines chain devices into
single commands with every safety gate applying per step.

### Added

- **Hybrid local/cloud router** — configure a small local model (`configurations.models.local`) and short device commands ("turn off the kitchen light", "goodnight") answer from it in ~1-2s, **continuing to work with the internet completely down** (the router falls back to local automatically when the primary is unreachable). Everything else — memory, reasoning, tool loops mid-flight — goes to the primary model unchanged. Opt-in (`routing.fast_intent_local`), deny-by-default. The local model is pre-warmed at boot so the first command doesn't pay the model-load time. Verified live: with the primary pointed at an unreachable host, "turn off the kitchen light" still flipped the real Home Assistant entity.
- **Smart-home routines** — say "Goodnight." and the house responds: lights off → doors locked → temperature set, one command. Routines are named chains expanded against the live device registry and executed step-by-step through the Controller, so **every existing safety gate (capability, tier, rate limit, PIN) applies to every step** — there is no stored PIN and no bypass: locking a door inside a routine demands the PIN exactly like a manual lock. Built-ins: `goodnight`, `good_morning`, `leaving_home`, `movie_time`. Missing device classes are skipped with an honest note (a routine written for a three-bedroom house runs fine in a studio), and partial success is the design — comfort steps complete even when a safety step refuses. Verified live, answered by the *local* model: "Goodnight." turned off the real lights, reported PIN-required on the lock (door stayed unlocked), and locked it when the PIN was supplied in the follow-up.
- **Instruction seeding** (`instruction.Store.SaveSeed`, idempotent) — built-in behavioral instructions (e.g. "goodnight" triggers the routine even as a single word) are ensured at bootstrap; found live: a small local model replied socially instead of calling the routine tool until the instruction tier pushed it.

### Fixed

- **Tool definitions now flow through the hybrid router** — the Factory's `SetTools` previously found no target on the router and silently dropped tool definitions, leaving every routed model "without skills".
- **Router heuristic made shape-based** — the first version gated on message count, so any session history silently degraded fast intents to the primary model; routing now inspects the shape of the final user turn.

### Documentation

- Smart-home guide: routines section with the live demo transcript; the hybrid router section (config, pre-warm, offline story).
- Config reference: `models.local`, `models.local_base_url`, `models.routing.fast_intent_local`.
- README: the v0.7 banner tells the combined story — one word, whole house, gates intact, offline-capable.

## [0.6.0] — 2026-10-05 — Smart Home Edition

The first release where AI Butler acts on your house: a real Home Assistant
integration with a three-tier safety model, plus the reliability and honesty
fixes from the 2026-10 live QA pass (Ollama Cloud + local models + a real
Home Assistant 2026.9.4 instance).

### Added

- **Home Assistant adapter** — `configurations.iot.adapter: homeassistant` connects to a real HA instance over its REST API: entity discovery at boot, service-call mapping (lights/switches/climate/covers/locks/alarms/media), sensor state parsing, and URL normalization. The three-tier safety model classifies entities automatically (sensors → tier 1, comfort devices → tier 2, locks/alarms/garage covers → tier 3, always PIN-gated). Tier policy is upgrade-only: config or runtime discovery can never downgrade a safety device below tier 3. Validated live against Home Assistant 2026.9.4.
- **`aibutler iot` command** — `set-pin` (bcrypt, 4-12 digits), `verify-pin`, `status`. Previously there was no way to set the tier-3 safety PIN.
- **`configurations.iot.safety_control_enabled`** — explicit, deny-by-default grant of the `iot.safety.control` capability. Per-call confirmation + PIN gates remain regardless.
- **Editor extension API** — `/api/vscode/{ask,explain,fix,tests}` endpoints in the webchat power the VS Code extension, running editor commands through the full agent pipeline. (The extension previously pointed at a route that never existed and always 404'd.)
- **Chat history survives reload** — `/api/history` rehydrates the conversation on page load; the panel no longer starts blank after a refresh. Sessions match by IP prefix (browser ports change per connection), with cross-account isolation tested. Explicit "New chat" still starts clean.
- **Bidirectional MCP client** — protocol 2025-06-18 with elicitation and structured output; server→client traffic demultiplexed over the stdio transport; elicitation answered per `configurations.mcp.elicitation_policy` (`decline` by default, opt-in `accept-defaults`).

### Fixed

- **PIN values can no longer leak through model context (security)** — the agent could previously quote a working safety PIN back in prose ("the PIN that worked earlier was 2468"). Three layers: PIN patterns join the audit-log redactor; tool-call inputs stored in history are redacted (live calls still verify the real PIN); stored history redacts PINs on every model request; a system-prompt rule refuses to repeat credentials even if asked. Verified live: unlock works with the PIN, and asking "what was the PIN?" is refused *because the PIN genuinely no longer exists in context*.
- **Failed agent runs no longer stick in `running` state** — `failWith` persists the `failed` state; a boot-time recovery janitor marks orphaned agents from crashed runs as failed.
- **`AIBUTLER_DATA` is honored** — the Docker image, systemd unit, and Helm chart have always set it; the binary now reads it (default remains `~/.aibutler`). Containerized data paths documented in deploy guides are now real.
- **Ollama Cloud usage is priced** — hosted models on `ollama.com` were displayed as $0.00 in the Spending panel because non-claude/gpt/gemini/grok names fell through to "local" pricing. Paid endpoints are now classified per-token; local endpoints stay free.
- **Provider failures surface in chat** — a 401/410/404 from the model provider previously rendered an empty assistant bubble while the terminal logged the real error. The router now sends categorized, actionable messages (e.g. "model retired — pick a current one" for 410).
- **Docker port story aligned** — the image and compose files exposed 8080 while the binary serves 3377 by default; both now match (3377 web, 8081 A2A).
- **Stale static assets** — `/static/*` now sends `Cache-Control: no-cache` and the PWA service-worker cache version was bumped, so installed clients pick up UI updates instead of serving cached JavaScript indefinitely.
- **CVE fixes from the weekly govulncheck** — Go toolchain 1.26.5 → 1.26.6 (GO-2026-6218 net/url, GO-2026-6090 crypto/tls) and golang.org/x/text 0.38.0 → 0.39.0 (GO-2026-5970). govulncheck reports zero.

### Documentation

- README: smart-home headline + "Just shipped" banner; honest counts (147 packages, 2,191 tests, 77 tables, 22 migrations, 16 direct deps); a Connect-your-smart-home quick-start; beta rows updated for shipped features.
- The full D1–D15 truth pass: deployment guides (real launchd plist, `deploy/systemd/` paths, `AIBUTLER_DATA`), eleven "planned" labels removed from shipped features, Go 1.26+ everywhere, `llms.txt` completed, and the eval baseline re-published on a current hosted model (5/7, up from 4/7 — the old baseline's glm-5.1 was retired by Ollama Cloud on 2026-09-25).

- **Home Assistant adapter** — `configurations.iot.adapter: homeassistant` now connects to a real HA instance over its REST API: entity discovery at boot, service-call mapping (lights/switches/climate/covers/locks/alarms/media), sensor state parsing, and URL normalization. The three-tier safety model classifies entities automatically (sensors → tier 1, comfort devices → tier 2, locks/alarms/garage covers → tier 3, always PIN-gated). Tier policy is upgrade-only: config or runtime discovery can never downgrade a safety device below tier 3. Validated live against Home Assistant 2026.9.4.
- **`aibutler iot` command** — `set-pin` (bcrypt, 4-12 digits), `verify-pin`, `status` (adapter/token/PIN state). Previously there was no way to set the tier-3 safety PIN.
- **`configurations.iot.safety_control_enabled`** — explicit, deny-by-default grant of the `iot.safety.control` capability. Per-call confirmation + PIN gates remain regardless.
- **Editor extension API** — `/api/vscode/{ask,explain,fix,tests}` endpoints in the webchat power the VS Code extension, running editor commands through the full agent pipeline. (The extension previously pointed at a route that never existed and always 404'd.)

### Fixed

- **Failed agent runs no longer stick in `running` state** — `failWith` persists the `failed` state; a boot-time recovery janitor marks orphaned agents from crashed runs as failed.
- **`AIBUTLER_DATA` is honored** — the Docker image, systemd unit, and Helm chart have always set it; the binary now reads it (default remains `~/.aibutler`). Containerized data paths documented in deploy guides are now real.
- **Ollama Cloud usage is priced** — hosted models on `ollama.com` were displayed as $0.00 in the Spending panel because non-claude/gpt/gemini/grok names fell through to "local" pricing. Paid endpoints are now classified per-token; local endpoints stay free.
- **Provider failures surface in chat** — a 401/410/404 from the model provider previously rendered an empty assistant bubble while the terminal logged the real error. The router now sends categorized, actionable messages (e.g. "model retired — pick a current one" for 410).
- **Docker port story aligned** — the image and compose files exposed 8080 while the binary serves 3377 by default; both now match (3377 web, 8081 A2A).

### Documentation

- README dashboard count corrected to 7 panels (Missions panel shipped with the mission engine).
- Verified counts updated (147 packages, 2,191 tests, 77 tables, 22 migrations, 16 direct deps).
- Stale `website && npm run dev` instruction replaced with a pointer to the separate docs-site repo.
- Quick-start no longer claims a filesystem MCP server is connected by default (built-in `file.*` tools serve the same walkthrough).
- "Planned" labels removed from shipped features (reminders, habits, journal.read, contact.birthdays, budget_check, weather/maps/news providers, WhatsApp, PDF extraction, Edge TTS/ElevenLabs/Deepgram, subagent/background agent types).
- Deployment guides fixed: real launchd plist, correct `deploy/systemd/` paths, `AIBUTLER_DATA` (not the fictional `AIBUTLER_HOME`), Go 1.26+ requirement everywhere, ports aligned to 3377.

### Testing — Linux Tier 4 validated end-to-end in CI

- Added live desktop tests (`internal/desktop/live_test.go`, gated by
  `AIBUTLER_DESKTOP_TESTS=1`) that exercise the real backends against a
  live display: a genuine screen capture (asserts PNG) and real
  synthetic input (click / type / named keys).
- New CI job **"Desktop Tier 4 (Linux live)"** runs them on an Xvfb
  virtual display with `scrot` + `xdotool` installed — so the Linux
  screen-capture and input backends are now validated on every push,
  not just unit-tested. (Verified locally first via Docker + Xvfb on
  linux/arm64: scrot produced a 17 KB PNG and xdotool injected input
  cleanly.) The Windows backend still awaits validation on a real
  interactive desktop session.
- **Docs:** added `docs/computer-use/TIER4-VALIDATION.md` — the per-OS
  validation matrix, the Docker + Xvfb recipe for Linux, why the Windows
  backend can't be validated in containers (no Windows containers on
  non-Windows hosts; no interactive `winsta0` session inside containers)
  or reliably in standard CI, and a manual runbook to validate Windows
  on a real desktop.

---

## [0.5.1] — 2026-06-23

### Added — Cross-OS Tier 3 (Linux + Windows accessibility tree)

Tier 3 (the read-only accessibility-tree reader, `accessibility.read_ui`)
shipped macOS-only in v0.4.4. It now works on **Linux and Windows** too —
completing the cross-platform automation story alongside the cross-OS
Tier 4 in v0.5.0. All backends stay zero-CGO: macOS shells out to
`osascript`, Windows to PowerShell, and Linux talks AT-SPI2 over D-Bus via
`godbus` (already a dependency). The single static binary is unchanged.

- **Read UI tree** (`accessibility.read_ui {app, depth}`):
  - macOS — System Events via `osascript` (unchanged)
  - Windows — PowerShell + .NET UIAutomation: walks the named process's
    main-window `AutomationElement` tree (`pwsh` preferred, falls back to
    `powershell.exe`)
  - Linux/FreeBSD — AT-SPI2 over D-Bus: resolves the a11y bus address
    (`org.a11y.Bus.GetAddress`), finds the application in the registry,
    and recurses its element tree; a clear "install/enable at-spi2-core"
    error when the a11y bus isn't available

All three backends emit the same tab-delimited, indented
`<indent>role\tname\tvalue` snapshot, so callers see one consistent shape
regardless of OS.

### Internals

- `internal/accessibility` refactored to a per-OS dispatch model
  (`accessibility.go` macOS + new `windows.go` + `linux.go`), all backends
  compiled on every platform (runtime-dispatched, no build tags) so
  cross-compilation and clear "unsupported OS" errors both work.
- The Windows UIAutomation script passes the app name and depth as
  positional args (never interpolated into the script body) and emits tabs
  via `[char]9`, so there is no PowerShell injection surface and no
  fragile raw-string escaping.

### Security

The Tier 2 security model is unchanged and applies on every OS: an
allowlist of inspectable application names (empty allowlist denies
everything — reading another app's UI is information disclosure, so it's
gated even though it's read-only), an app-name injection guard
(quote/backslash/newline rejected), a bounded execution timeout, capped
output, and `tool.accessibility.read` capability gating at the dispatcher.

### Tests + validation

New unit tests cover the Windows UIAutomation script shape (positional-arg
passing, no app-name interpolation, `[char]9` tabs, no stray backticks),
the PowerShell resolver, the Linux AT-SPI property-variant formatter, and
per-OS dispatch (a supported OS never reports "unsupported"). The Linux
AT-SPI backend is now **validated end-to-end in CI** (`Accessibility
Tier 3 (Linux AT-SPI live)` job): a private session D-Bus auto-activates
at-spi2-core, an Xvfb display hosts a GTK app, and the env-gated live test
(`AIBUTLER_ACCESSIBILITY_TESTS=1`) walks its real UI tree over godbus. The
Windows backend awaits a real interactive desktop (UIAutomation can't run
in containers) — runbook in `docs/computer-use/TIER3-VALIDATION.md`. Full
repo `go test -race -count=1 ./...` passes; cross-compiles clean for
darwin/linux/windows/freebsd under `CGO_ENABLED=0`.

---

## [0.5.0] — 2026-06-17

### Added — Cross-OS Tier 4 (Linux + Windows vision + input)

Tier 4 (screen capture + synthetic mouse/keyboard) shipped macOS-only
in v0.4.5. It now works on **Linux and Windows** too, all via zero-CGO
shell-out to standard tools — so the single static binary is unchanged.

- **Screen capture** (`screen.capture`):
  - macOS — `screencapture` (unchanged)
  - Linux/FreeBSD — first available of `grim` (Wayland),
    `gnome-screenshot`, `spectacle` (KDE), `scrot`, `maim`, or
    ImageMagick's `import`; a clear "install one of …" error when none
    is present
  - Windows — PowerShell + .NET `System.Drawing` (`CopyFromScreen`)
- **Synthetic input** (`input.click` / `input.type` / `input.key`):
  - macOS — `osascript` / System Events (unchanged)
  - Linux/FreeBSD — `xdotool` (X11); a clear "install xdotool" error
    when absent, noting Wayland needs a compositor-specific tool
  - Windows — PowerShell: `user32` `SetCursorPos` + `mouse_event` for
    clicks, `SendKeys` for typing and named keys

### Internals

- `internal/desktop` refactored to a per-OS dispatch model
  (`desktop.go` + new `capture.go` + `input.go`), all backends compiled
  on every platform (runtime-dispatched, no build tags) so cross-
  compilation and clear "unsupported OS" errors both work.
- A single cross-OS key table maps friendly names (return, tab, arrows,
  …) to each backend's representation: macOS virtual key codes, X11
  keysyms, and Windows `SendKeys` tokens.

### Security

The two-gate model is unchanged and applies on every OS: synthetic
input requires both the `tool.input.control` capability AND the
explicit `AIBUTLER_ENABLE_SYNTHETIC_INPUT=1` enable flag (default off).
Each backend escapes injected text for its own tool — AppleScript
literal escaping (macOS), `--`-terminated exec args with no shell
(`xdotool` type), and `SendKeys` metacharacter brace-escaping with the
text passed as a positional arg, never interpolated into the script
(Windows). Coordinates are validated non-negative; newlines in typed
text are rejected (use `input.key "return"`).

### Tests + validation

New unit tests cover the `SendKeys` escaper, key-table completeness
(every supported key resolves on all three backends), the Linux
capture-tool preference order, and per-OS dispatch (a supported OS
never reports "unsupported"). The macOS backends are exercised live;
the Linux and Windows backends are unit-tested for command
construction / escaping / key mapping, with real on-device behaviour
to be validated on those platforms. Full repo `go test -race -count=1
./...` passes (130 packages); cross-compiles clean for
darwin/linux/windows amd64 + linux/arm64 under `CGO_ENABLED=0`.

---

## [0.4.6] — 2026-06-17

### Changed — SQLite dependency upgrade (go-sqlite3 v0.35 / wasm v3)

Upgrades the SQLite stack and picks up grouped dependency bumps that
Dependabot proposed but could not land safely on its own:

- `github.com/ncruces/go-sqlite3` 0.34.2 → 0.35.0
- `github.com/ncruces/go-sqlite3-wasm` v2 → v3 (major)
- `golang.org/x/crypto` 0.51.0 → 0.53.0, `golang.org/x/text`
  0.37.0 → 0.38.0 (plus indirect `x/sys`, `x/term`)

### Fixed

- **FTS5 registration for go-sqlite3 v0.35 / wasm v3.** As of this
  release FTS5 is no longer compiled into the default WASM build and
  must be registered per connection via the new
  `github.com/ncruces/go-sqlite3/ext/fts5` extension. The bare version
  bump (as Dependabot proposed) broke the memory layer — every
  `CREATE VIRTUAL TABLE ... USING fts5(...)` failed with
  "no such module: fts5", taking down ~11 database-backed tests. The
  fix registers FTS5 in the existing `driver.Open` connection hook
  (`internal/db`), alongside the pure-Go vector functions.
- Removed the now-deprecated `github.com/ncruces/go-sqlite3/embed`
  blank imports (3 sites). The package is a no-op in v0.35 and printed
  a "you're unnecessarily importing embed" line on every run.

Full repo `go test -race -count=1 ./...` passes (130 packages);
cross-compiles clean for linux/arm64 + windows/amd64 under
`CGO_ENABLED=0`; `govulncheck` reports no vulnerabilities.

---

## [0.4.5] — 2026-06-15

### Added — Tier 4 vision + input primitives

The last-resort automation tier: screen capture and synthetic
mouse/keyboard control, for when no Tier 0–3 path (native API, MCP,
scripting, accessibility) can do the job. Completes the 5-tier
automation framework.

- **`internal/desktop` package** with a `Controller` and four tools:
  - **`screen.capture`** — full-screen screenshot, returned as a
    base64 PNG data URI. Gated by `tool.screen.capture`.
  - **`input.click`** / **`input.type`** / **`input.key`** — synthetic
    pointer click at coordinates, text entry, and named special keys
    (return, tab, escape, arrows, etc.). Gated by `tool.input.control`.
- **Zero-CGO, shell-out implementation.** macOS only in this revision:
  `screencapture` for the screenshot, `osascript` / System Events for
  mouse + keyboard — all built-in OS tools, no third-party install, no
  CGO. The single static binary is preserved. Linux (scrot/ImageMagick
  + xdotool) and Windows (.NET + SendKeys) are scoped follow-ups; the
  tools return a clear macOS-only error elsewhere.

### Security

Synthetic input is the highest-risk capability in the system — it can
drive any application with no per-app scoping — so it carries **two
independent gates**:

1. The `tool.input.control` capability (opt-in grant), AND
2. An explicit enable flag (`Controller.EnableInput`, default OFF),
   wired in the CLI to the `AIBUTLER_ENABLE_SYNTHETIC_INPUT=1`
   environment variable. Input stays dead even if the capability is
   granted, until an operator deliberately turns it on.

`input.type` escapes text for the AppleScript string literal and
rejects embedded newlines (use `input.key "return"`); `input.click`
rejects negative coordinates. Screen capture (read-only) uses the
separate, lower-risk `tool.screen.capture` gate.

### Tests

7 tests covering input-disabled-by-default (both gates), the macOS-only
OS gate for capture + input, unknown-key rejection, newline rejection,
tool registration, and registry-level denial while input is disabled.
Full repo `go test -race -count=1 ./...` passes across all 130
packages; cross-compiles clean for linux/arm64 and windows/amd64 under
`CGO_ENABLED=0`. No new dependencies.

### Milestone

With Tier 4 landed, the full **5-tier automation framework** (Tier 0
native API · Tier 1 MCP · Tier 2 native scripting · Tier 3
accessibility · Tier 4 vision+input) is in place — preferring the
cheapest, most deterministic tier and falling back to vision-driven
input only as a last resort.

---

## [0.4.4] — 2026-06-15

### Added — Tier 3 accessibility-tree reader

A read-only view of an application's on-screen UI element hierarchy
(buttons, fields, labels — their roles, names, and values). Tier 3
sits between native scripting (Tier 2) and vision-driven input
(Tier 4): it lets an agent understand what's on screen in a
structured, deterministic way without screenshots or pixel reasoning,
then act via Tier 2 scripting.

- **`internal/accessibility` package** — new `Reader` with the same
  security model as the Tier 2 executors: an app-name allowlist
  (empty denies everything), bounded timeout, capped output, an
  action recorder, and capability gating via `tool.accessibility.read`.
- **`accessibility.read_ui` tool** — returns a depth-bounded (1–5),
  indented, tab-delimited snapshot of a named application's front-window
  UI tree.
- **Zero-CGO, shell-out implementation.** On macOS the reader queries
  the System Events accessibility bridge via `osascript` — no
  Objective-C / CGO, so the single static binary is preserved. The
  app name is validated to contain no quote/backslash/newline before
  it's interpolated into the AppleScript, defending against script
  injection on top of the allowlist.
- **Honest cross-platform scoping.** Linux (AT-SPI over D-Bus) and
  Windows (UIAutomation via PowerShell) readers are not yet
  implemented; `accessibility.read_ui` returns a clear, actionable
  error on those platforms pointing to the existing `shell.dbus` /
  `shell.powershell` tools. Both have a zero-CGO path and are scoped
  follow-ups.
- A default app allowlist (Finder, System Events, Notes, Calendar,
  Reminders, Mail, Safari, Music, TextEdit, Preview) is used when the
  operator opts in to default allowlists; otherwise nothing is
  inspectable.

### Tests

9 tests covering allowlist denial (including empty-allowlist
deny-all), script-injection rejection, the non-macOS OS gate, the
generated-AppleScript shape (depth → nested element walks), and tool
registration / dispatch. Full repo `go test -race -count=1 ./...`
passes across all 129 packages; cross-compiles clean for linux/arm64
and windows/amd64 under `CGO_ENABLED=0`.

---

## [0.4.3] — 2026-06-15

### Added — Real browser automation (chromedp)

`internal/browser` gains a real, JavaScript-capable browser backend.
Previously it was HTTP-only with an `InteractiveClient` that merely
*described* the click/type/submit it would perform; now those actions
drive an actual headless Chrome/Chromium via chromedp (pure Go, no
CGO).

- **`browser.ChromeClient`** (new `chrome.go`) — manages one persistent
  headless-Chrome session over the DevTools Protocol: `Navigate`,
  `Click`, `Fill`, `SelectOption`, `Submit`, `ReadText`, `Screenshot`,
  `EnsureOn` (state-preserving re-navigation), `Close`. Calls are
  serialized; the browser is launched lazily and tied to the
  persistent context so multi-step flows (navigate → fill → click →
  submit) share live page state.
- **Interactive tools now execute for real.** `browser.click` /
  `browser.type` / `browser.select` / `browser.submit` perform live
  actions when a Chrome binary is present. All existing security
  pre-checks still run identically in both modes: cross-domain
  blocking, never-type-into-password-fields, and submit confirmation.
- **`browser.read_page`** (new tool) — loads a URL in the live browser
  (executing JavaScript) and returns the rendered title + visible
  text, for JS-heavy pages where `browser.navigate` (static HTTP
  fetch) returns little. `browser.navigate` and `browser.extract_links`
  stay HTTP-only and fast.
- **`browser.screenshot` is now real** — returns a base64 PNG data URI
  of the rendered page when Chrome is available.

### Graceful degradation

Chrome/Chromium is an external runtime dependency. `ChromeClient`
detects the binary across platform-standard locations; when none is
found, `Available()` is false, the interactive tools fall back to the
pre-v0.4.3 validated-description behaviour, and `browser.read_page` /
`browser.screenshot` return a clear "install Chrome" error rather than
crashing. The single-static-binary build is unchanged — Chrome is only
needed at runtime for the live features.

### Dependencies

- Adds `github.com/chromedp/chromedp` (pure Go, no CGO) and its
  transitive tree. The zero-CGO single-binary commitment is preserved;
  cross-compiles verified for linux/arm64 and windows/amd64.
  `govulncheck` reports no vulnerabilities in the new dependency tree.

### Tests

6 live integration tests (real headless Chrome) covering navigate +
title/text, JavaScript rendering, fill+click reflecting on the live
DOM, PNG screenshot, the interactive live-click path, and the HTTP
client's `RenderText`. They are gated behind
`AIBUTLER_BROWSER_TESTS=1` (and a Chrome-availability check) so they
run locally / on demand but skip on standard CI — GitHub runners ship
Chrome, but cold browser startup there is too slow and flaky to gate
on. Existing HTTP-only + description-fallback tests are unchanged.

### Fixed

- **Test robustness:** `bus.TestCompeting_ExactlyOneSubscriberPerMessage`
  no longer asserts that every subscriber receives at least one message
  — that's not a guaranteed property of shuffle-first-ready competing
  delivery (a consistently slower goroutine under CI load can receive
  zero). It now asserts the deterministic exactly-once invariant
  (12 publishes → 12 deliveries) plus a robust non-degenerate
  distribution check. Unrelated to the browser work; fixed here because
  the flake surfaced on this release's CI run.

---

## [0.4.2] — 2026-06-15

### Security — Tier 2 executor allowlist hardening

A multi-agent adversarial audit of the Tier 2 native-automation
executors (shipped in v0.2.0) surfaced and fixed **10 confirmed
allowlist bypasses**. The shared root cause across most: the allowlist
validated only the *first* token/statement while the OS interpreter ran
the *entire* submitted script. No public exploitation is known; these
are hardening fixes. All 10 have dedicated regression tests.

**AppleScript (`internal/shell/applescript`)** — 4 fixes:
- The matcher now validates the WHOLE script, not just the first
  statement. Every `tell application/process "X"` target must be
  allowlisted (closes the multi-`tell` bypass where an allowed first
  `tell` smuggled a second `tell` to a denied target).
- `do shell script` / `do script` (arbitrary shell / arbitrary
  AppleScript) are denied unless an explicit `"do shell script"`
  allowlist entry opts in — previously they rode through any
  bare-verb or allowed-leading-statement script.
- Statement separators are normalized (CR, CRLF, U+2028, U+2029 → LF)
  before parsing, closing the `\r`-separator variant.

**PowerShell (`internal/shell/powershell`)** — 3 fixes:
- Statement chaining and sub-expressions (`;`, `|`, `&`, backtick,
  `$(...)`, `@(...)`, newlines) are rejected before the allowlist
  check. The allowlist validates only the first cmdlet but
  `pwsh -Command` runs the whole string, so an allowlisted producer
  cmdlet could otherwise smuggle arbitrary downstream stages. The
  guard fails closed (also rejects these metacharacters inside quoted
  strings).

**D-Bus (`internal/shell/dbus`)** — 2 fixes:
- The bus kind is now part of the allowlist match: a session-bus grant
  no longer authorizes a privileged system-bus call. Legacy 4-part
  entries are session-bus-only; system-bus calls require an explicit
  `system:`-prefixed 5-part entry. **Behavior change:** existing
  4-part allowlist entries that were relied upon for system-bus calls
  must add a `system:` prefix.
- Trailing-`*` wildcards on the dot-separated service/interface and
  slash-separated object path are now segment-bounded, so
  `org.freedesktop.login1*` no longer leaks into the sibling service
  `org.freedesktop.login1Manager`. Method-name wildcards stay plain
  prefixes (`Get*` still matches `GetAll`).

**Shortcuts (`internal/shell/shortcuts`)** — 1 fix:
- Name matching folds only ASCII A-Z instead of using Unicode case
  folding. Go's `EqualFold` treats confusables like U+212A (KELVIN
  SIGN) as ASCII `k`, which let a look-alike name pass the allowlist
  as "Backup" while `shortcuts run` could resolve a different,
  attacker-created shortcut.

### Notes

- The audit was run as an adversarial find→verify workflow: per-executor
  finders proposed candidate bypasses with concrete exploit inputs, and
  independent skeptical verifiers traced each through the real matcher
  to confirm or refute. 13 candidates → 10 verified real → 3 rejected.
- No new dependencies; all fixes are pure-Go and preserve the zero-CGO
  single-binary build. Cross-compiles verified for linux/arm64,
  windows/amd64, darwin/arm64.

---

## [0.4.1] — 2026-06-15

### Added — Replanning under parallel dispatch

LLM-driven replanning (shipped in v0.3.0 for sequential missions) now
works in parallel mode too. A failing step in a `SetPlanParallel`
mission no longer terminates the whole mission when a `Replanner` is
configured — instead the supervisor recovers.

- **Parallel replan in the supervisor.** When a step fails in
  `runParallel`, the supervisor lets any in-flight peer steps drain
  (records their results) and then, at that settled point, consults
  the configured `Replanner` exactly as the sequential path does. On
  success it persists the replacement via `Manager.Replan`, rebuilds
  the parallel dispatch state from the refreshed plan, and continues
  the DAG loop. `ErrReplanRejected` or an exhausted `MaxReplans` cap
  fails the mission as before. The cap is per-mission across both
  dispatch modes.
- **`Manager.Replan` supersede generalized.** Replanning now
  supersedes *every* still-`created` step (marking it `cancelled`,
  "superseded by replan"), regardless of its position relative to the
  failed step. In sequential mode this is unchanged (all unstarted
  steps already follow the failure). In parallel mode it correctly
  catches steps that were blocked on a dependency and sit *earlier* in
  created-order than the failure — which would otherwise orphan the
  post-replan DAG into a false deadlock.

### Changed

- **`runParallel` skips terminal steps by authoritative `State`**
  rather than by tracking a separate `failed` map (now removed as
  dead state). The DAG-completion check treats completed, cancelled,
  and superseded-failed steps all as "settled," so a post-replan plan
  with an audit-relic failed step completes cleanly instead of
  tripping the deadlock guard. New `buildParallelState` helper
  re-derives the dispatch-tracking maps at entry and after each
  replan.

### Fixed

- **Toolchain bumped to go1.26.4** (carried from the v0.4.0 release
  commit) — resolves stdlib CVEs GO-2026-5039 (net/textproto) and
  GO-2026-5037 (crypto/x509). `govulncheck ./...` reports clean.

### Notes

- Parallel replan waits for the in-flight drain so the Replanner sees
  a consistent snapshot (no steps mid-execution). The replacement
  steps replace the entire unstarted remainder of the plan.
- An LLM `Replanner` emits leaf steps; if a future Replanner emits
  grouped steps (with `SubSteps`), the supervisor re-hydrates them
  from the rewritten `PlanJSON` after the replan, so the manager tier
  composes with replanning.

---

## [0.4.0] — 2026-06-02

### Added — Manager tier (3-level hierarchy)

The mission engine grows a middle tier: supervisor → manager → worker.
Previously every plan step dispatched directly to a worker; now a step
can carry a list of sub-steps and be delegated to a manager that
decomposes and aggregates them.

- **`mission.Step.SubSteps []Step`.** A step carrying a non-empty
  `SubSteps` list is a "grouped step." It rides in the mission's
  `PlanJSON` (no schema migration — the `mission_steps` table is
  unchanged; sub-steps live only in the plan blob and are dispatched
  at run time). `omitempty` keeps existing plans parsing identically.
- **`internal/agent/manager` package.** A `Manager` subscribes to the
  new `mission.{id}.manager_dispatch` topic via competing-consumer.
  On receiving a grouped step it decomposes the sub-step list,
  dispatches each sub-step to the same worker pool the supervisor
  uses, awaits each result, and aggregates the outputs (one
  `sub_id: output` line each) into a single parent-level `Result`
  published on the events topic. A single failing sub-step terminates
  the group with a parent-level error.
- **Supervisor routing.** `runStep` (sequential) and the parallel
  dispatch loop now route grouped steps to `manager_dispatch` with the
  sub-step list JSON-encoded in `Task.Input`; leaf steps still go
  straight to a worker. A new `hydrateSubSteps` helper merges the
  `SubSteps` structure from `PlanJSON` onto the runtime steps loaded
  from the store (matched by ID). The supervisor's result-wait loop is
  unchanged — it matches the parent step ID whether the result came
  from a worker or a manager.
- **`missionruntime` spawns a Manager per mission** alongside the
  supervisor + worker. It parks idle on the `manager_dispatch`
  subscription for plans with no grouped steps (one goroutine), so the
  spawn path stays uniform and leaf-only missions behave exactly as in
  v0.3.x.

### Fixed

- **`mission.Manager.setPlan` now allocates step IDs before marshaling
  `PlanJSON`.** Previously IDs were allocated *after* the plan blob was
  serialised, so a caller passing steps with empty IDs got a `PlanJSON`
  with blank IDs that didn't match the allocated `mission_steps` row
  IDs. Harmless for leaf-only plans, but it would have silently broken
  the manager tier's `hydrateSubSteps` (which matches by ID). Sub-steps
  now get IDs allocated too, since the manager dispatches and matches
  them by ID.

### Notes

- **Scope:** one level of delegation (supervisor → manager → worker).
  Sub-steps are leaf-level — a sub-step cannot itself carry `SubSteps`
  (no recursive manager nesting). Sub-step execution within a group is
  sequential. Both are follow-ups.
- Fully backwards compatible: plans with no grouped steps dispatch
  every step directly to a worker, exactly as before. No config flag,
  no migration.

---

## [0.3.1] — 2026-06-02

### Added — Mission dashboard panel in webchat

- **New "Missions" panel in the sidebar nav.** Consumes the existing
  `/api/dashboard/missions/*` endpoints (shipped in v0.1.0) and
  renders them as a first-class UI surface alongside Chat, Home,
  Memories, Connected Apps, and Spending.
- **Header stats** — active / completed / failed counts and total
  cost across all missions, sourced from `/api/dashboard/missions/stats`.
- **Recent missions list** — goal, state badge with `waiting_user`
  pulse animation, step count, cost, age. Toggle to include
  terminal-state missions.
- **Per-mission detail subview** — click a mission to drill in. Every
  step is rendered with its state (colour-coded left border:
  green=completed, blue=running, red=failed, orange=waiting_user,
  grey=cancelled), the worker's output or error inline, and a **live
  event tail** showing the most recent 50 events newest-first
  including the v0.3.x `mission.confirmation_required` and
  `mission.replanned` events.
- **2-second polling** while the panel is open; stops automatically on
  panel switch. No SSE / WebSocket — append-only event log + low poll
  rate keeps the implementation simple and reconnect-free.
- **Theme-aware** (light/dark) and **mobile-responsive** — matches
  the existing webchat panel conventions.

All state changes (pause / resume / cancel, mission creation, plan
authoring) still happen via the agent-facing `mission.*` tools — the
dashboard panel is read-only by design.

### Added — Mid-mission auto-pause on capability confirmation

- **`capability.ConfirmationRequiredError` + `capability.ErrConfirmationRequired`.**
  New structured error type returned by the tool dispatcher when a
  capability check resolves to allowed AND `RequiresConfirmation`.
  Carries the capability resource ID and engine reason; sentinel
  detection via `errors.Is(err, capability.ErrConfirmationRequired)`
  or structured recovery via `errors.As`. Previously the
  `RequiresConfirmation` flag was plumbed through the engine but
  silently ignored at the tool dispatch layer — this commit wires it
  end-to-end.
- **`worker.Result.NeedsConfirmation` + `Result.ConfirmationReason`.**
  Distinguishes "this step did not run because the underlying
  capability requires explicit approval" from a real failure. The
  worker detects `capability.ConfirmationRequiredError` via
  `errors.As`, sets the fields, and publishes the Result with
  `Success=false` + `NeedsConfirmation=true`.
- **Supervisor auto-pause path.** `runStep` branches on
  `NeedsConfirmation` BEFORE the success/failure split. It marks the
  step `State=waiting_user` (NOT failed), stamps the reason in
  `Step.Error`, leaves `CompletedAt` unset, emits a
  `supervisor.step_paused` event, and returns a `stepNeedsConfirmationError`.
  `runSequential` catches it, emits a `mission.confirmation_required`
  event with `{step_id, reason}` payload, calls `Manager.Pause` to
  transition the mission to `waiting_user`, and exits with
  `ErrMissionPaused`. Replanning is bypassed entirely on the auto-
  pause path.
- **Runtime auto-resume.** `Runtime.scan` now lists missions in
  `StateRunning` (not just `StatePlanned`) on every poll tick. After
  the user calls `mission.interrupt action=resume`, the mission
  transitions back to running and the runtime spawns a fresh
  supervisor + worker pair on the next scan. The supervisor's cursor
  treats step `state=waiting_user` as non-terminal and re-dispatches
  cleanly.

### Added — Per-worker concurrent handling

- **`Worker.MaxConcurrent` field.** Caps how many tasks a single
  worker may process at once. Default 1 (preserves the historical
  one-task-at-a-time semantics — fully backwards compatible). Set
  to N > 1 to fan tasks out into goroutines bounded by an internal
  semaphore: when the worker is at the cap its receive loop blocks
  before consuming the next dispatch, so the bus's competing-
  consumer routing keeps pushing work to peer workers (or queues
  briefly until a slot frees up).
- **Clean shutdown.** `Worker.Run` now waits for every in-flight
  handler to complete before returning on context cancellation. With
  `MaxConcurrent=1` (the default) this is a single goroutine wait;
  with `MaxConcurrent=N` it's all N. No leaked goroutines and no
  silent result-publish races during shutdown.
- **`missionruntime.Options.WorkerMaxConcurrent`.** Runtime-level
  configuration plumbed through to every spawned `Worker`. Same
  zero-value-is-1 default. Useful when wiring the runtime to an
  LLM-backed executor: a single worker with `MaxConcurrent=5` can
  drive five concurrent LLM API calls rather than serialising them.

### Performance

- **9× wall-clock parallelism upper bound.** With 3 workers ×
  `MaxConcurrent=3`, up to 9 LLM API calls can be in flight
  simultaneously while the goroutine count and runtime overhead stay
  small. Verified by test: 3 tasks × 200 ms each on one worker with
  `MaxConcurrent=3` complete in ~205 ms wall-clock vs ~600 ms
  sequential.

### Notes

- Per-worker concurrency multiplies with cross-worker parallelism
  (the competing-consumer bus shipped in v0.2.2). With M workers ×
  `MaxConcurrent=N`, the effective in-flight cap is M×N tasks
  pool-wide. Existing single-task-per-worker deployments see no
  behaviour change.

---

## [0.3.0] — 2026-06-01

### Added — LLM-driven replanning on step failure

- **`supervisor.Replanner` interface + `Supervisor.Replanner` /
  `Supervisor.MaxReplans` fields.** When a step fails in sequential
  mode, the supervisor consults the configured `Replanner` for a
  replacement step sequence and continues from there instead of
  failing the mission. Each mission may be replanned up to
  `MaxReplans` times (default 3). The Replanner can return
  `ErrReplanRejected` to opt out of recovery for a specific failure;
  any other non-nil error is treated as an implementation failure
  and surfaced in the `mission.failed` reason. Existing missions
  without a configured Replanner keep the v0.2.x fail-fast
  behaviour — purely additive.
- **`supervisor.NoopReplanner`** — a Replanner that always returns
  `ErrReplanRejected`. Same semantics as leaving `Replanner` nil;
  useful in tests and as documentation.
- **`mission.Manager.Replan(missionID, fromStepID, newSteps, reason)`**
  — persistence-layer replanning. Appends replacement steps after the
  failed one, marks every still-unstarted original step that came
  after as `cancelled` (error: "superseded by replan"), rewrites
  `Mission.PlanJSON` to the union, and emits one
  `mission.replanned` event with payload
  `{from_step_id, new_step_count, superseded_step_ids, reason}`.
  The failed step itself stays in `state=failed` for the audit log;
  replanning never rewrites history.
- **`missionruntime.NewLLMReplanner(LLMReplannerConfig)`** — an
  LLM-backed `supervisor.Replanner`. Calls a configured
  `agent.ModelAdapter` directly with a strict JSON-output prompt
  (no tools, no nested agent loop, predictable cost), retries on
  malformed output up to `MaxRetries` (default 1), and translates
  an empty `steps` array to `ErrReplanRejected`. Per-call timeout
  is `Timeout` (default 30 s). Strips common LLM noise (markdown
  fences, leading/trailing prose) before parsing.
- **`missionruntime.Options.Replanner` /
  `Options.MaxReplans` / `Runtime.SetReplanner(...)`**. The runtime
  passes the configured Replanner to every spawned Supervisor.
  `SetReplanner` mirrors `SetExecutor` for hot-swap at app startup
  once the model adapter is resolved.

### Notes

- Replanning is **sequential mode only** in this revision. Parallel
  dispatch (`SetPlanParallel`) still fails the whole mission on the
  first failure; in-flight peers complete naturally but no replan
  attempt is made. Parallel-mode replanning has its own design
  problem (what to do with in-flight peers whose results are partway
  done) and is a separate follow-up.

---

## [0.2.3] — 2026-05-31

### Fixed

- **Data race in bus Unsubscribe vs concurrent in-flight publish**
  (supersedes v0.2.2). `UnsubscribeReliable` and `UnsubscribeCompeting`
  previously closed the subscriber channel. `tryPublishReliable` /
  `tryPublishCompeting` snapshot the subscriber slice under read-lock
  and then send on the chan after releasing the lock — closing the
  chan during that send window racing under `-race` and could panic
  ("send on closed channel") under the same goroutine timing in
  production. The race had been latent on the broadcast path since
  v0.2.0; v0.2.2's competing-consumer dispatch + worker's
  fire-and-forget `publishResult` goroutine made it reproducible in
  CI on `internal/agent/missionruntime`. Fix removes the close in
  both Unsubscribe paths — subscribers exit on their own context
  (worker and supervisor already do), and the chan is reclaimed by
  GC once the bus and the subscriber goroutine drop their references.
  Empty topic entries are now also pruned from the bus's internal
  map so the `*TopicCount` helpers report the actual count.
  `TestUnsubscribeReliable_RemovesAndCloses` renamed to
  `TestUnsubscribeReliable_RemovesFromTopic` and the assertion
  changed from "channel closes" to "topic disappears + subsequent
  publish returns `ErrNoSubscribers`."

## [0.2.2] — 2026-05-31

### Added — Parallel mission execution

- **`mission.Manager.SetPlanParallel(missionID, steps)`** — new sibling
  to `SetPlan`. Marks the plan for DAG dispatch in the supervisor:
  the supervisor walks `Step.DependsOn` as an authoritative dependency
  graph, dispatches every step whose dependencies are completed, and
  blocks on the next worker result rather than serialising at each
  step. Failure terminates the mission (already-in-flight peers
  publish their results, no new dispatches issued). Dangling
  `DependsOn` references are detected as deadlocks and surface a clear
  error.
- **`mission.Plan` struct + `mission.PlanFromJSON` helper** — the plan
  serialised in `Mission.PlanJSON` now carries a `Parallel bool` flag.
  `omitempty` keeps existing PlanJSON blobs parsing as
  `Parallel=false` — no migration needed.
- **Competing-consumer bus mode** — new `bus.SubscribeCompeting` /
  `bus.PublishCompeting` / `bus.UnsubscribeCompeting`. Each
  `PublishCompeting` message lands on EXACTLY ONE subscriber in the
  competing group; per-publish shuffle gives fair load distribution;
  busy peers fall through to ready peers via `SendTimeout`.
  Subscriber channels are unbuffered, so a send only completes when
  a subscriber is actively waiting in its receive select — clean
  "busy peer skipped" semantics with no queueing behind an already-
  busy worker. Independent of the existing broadcast
  `PublishReliable` / `SubscribeReliable` — same topic can have both
  kinds of subscribers, and a competing publish does NOT reach
  broadcast subscribers (and vice versa).
- **Worker + supervisor switched to competing-consumer for dispatch.**
  Worker uses `bus.SubscribeCompeting` for `mission.{id}.dispatch`;
  supervisor uses `bus.PublishCompeting`. Mission `.events` topic
  stays on broadcast so the dashboard and other observers can tail
  the event stream alongside the supervisor.

### Performance

- **Real wall-clock parallel execution.** With N workers competing for
  dispatched tasks, independent steps run concurrently. Verified by
  test: 3 independent steps × 200 ms each with 3 workers complete in
  ~220–370 ms wall-clock (best vs worst shuffle luck) vs ~600 ms
  sequential. CI-safe assertion bound is < 500 ms.

### Notes

- A single worker still handles one task at a time inside its own
  goroutine. Long-tail tasks could be fanned out into goroutines
  within a worker as a follow-up; today, scaling parallelism means
  running more worker instances.

[0.9.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.9.0
[0.8.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.8.0
[0.1.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.1.0
[0.6.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.6.0
[0.7.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.7.0
[0.2.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.2.0
[0.2.1]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.2.1
[0.2.2]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.2.2
[0.2.3]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.2.3
[0.3.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.3.0
[0.3.1]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.3.1
[0.4.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.0
[0.4.1]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.1
[0.4.2]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.2
[0.4.3]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.3
[0.4.4]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.4
[0.4.5]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.5
[0.4.6]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.4.6
[0.5.0]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.5.0
[0.5.1]: https://github.com/LumabyteCo/aibutler/releases/tag/v0.5.1
