<p align="center">
  <h1 align="center">AI Butler</h1>
  <p align="center"><strong>The open-source AI agent that connects everything.</strong></p>
  <p align="center">
    Multi-channel personal assistant with exceptional memory, any AI model, a real<br/>
    Home Assistant smart-home integration with PIN-gated safety, self-hosted.<br/>
    One Go binary. No dependencies. Works offline.
  </p>
  <p align="center">
    <a href="https://aibutler.dev">Website</a> ·
    <a href="https://docs.aibutler.dev">Docs</a> ·
    <a href="#quick-start">Quick Start</a> ·
    <a href="#whats-in-this-release">What's in this release</a> ·
    <a href="CONTRIBUTING.md">Contribute</a>
  </p>
</p>

<p align="center">
  <a href="https://github.com/LumabyteCo/aibutler/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/LumabyteCo/aibutler/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <a href="https://github.com/LumabyteCo/aibutler/actions/workflows/security.yml"><img alt="Security" src="https://github.com/LumabyteCo/aibutler/actions/workflows/security.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache%202.0-blue.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.27%2B-00ADD8">
  <img alt="CGO" src="https://img.shields.io/badge/CGO-not%20required-success">
  <img alt="Status" src="https://img.shields.io/badge/status-v0.9%20one-command-orange">
  <a href="https://github.com/LumabyteCo/aibutler/releases"><img alt="Release" src="https://img.shields.io/github/v/release/LumabyteCo/aibutler?include_prereleases&label=release"></a>
</p>

---

> **🚀 v0.9.0 — One-Command Setup: signed installer, onboarding, service & Docker.** AI Butler is an ambitious project — **147 packages, 2,403 passing tests, 59 internal security review passes.** The core (memory, webchat, scheduler, agent loop, MCP integration) is production-ready; several advanced features are in beta and labeled clearly below. We built this in the open and we'd love your help finishing it. [See what's ready →](#whats-in-this-release) · [Releases →](https://github.com/LumabyteCo/aibutler/releases)

> **✨ New in v0.9.0:**
> - **One-command `aibutler up`** — auto-port loopback startup, verified user-level Ollama install on clean machines, digest-pinned model catalog with fallbacks, minimal local config, and browser onboarding (live model status, optional vault-backed cloud key with live adapter reload, conservative defaults, persisted completion).
> - **Default-on local auth** — every loopback launch prints/uses a per-run handoff link exchanged for an `HttpOnly; SameSite=Strict` session cookie; WebChat, `/ws`, `/upload`, `/api/history`, and dashboard routes reject unauthenticated requests and validate `Host`; `/api/setup/`, `/api/vscode/`, `/api/mcp/v2` accept session cookie or vault-backed bearer token with JSON/origin checks.
> - **Signed releases + verified `get.aibutler.dev` installer** — keyless cosign signature on `checksums.txt`, SLSA build provenance attestations, shell + PowerShell installers that verify the signature and SHA-256, install user-local (no sudo), and run `aibutler up`; v0.9.0 is the first signed release (v0.8.0 intentionally stays unsigned and fails closed).
> - **Service auto-start + verified self-update** — `aibutler service install` writes a user-level systemd unit / LaunchAgent / Windows logon task (no sudo); `aibutler update` verifies the signed release, atomically replaces the binary, and rolls back if the new binary fails verification.
> - **Optional Docker Compose bundle** — `aibutler up --docker` generates and starts a loopback-published, persistent-volume Compose stack with handoff auth, Host guard, encrypted vault passphrase, and instance state; release tags publish a multi-arch cosign-signed `ghcr.io/lumabyteco/aibutler` image.
> - **Docs + screenshots** — one-command Quick Start, refreshed v0.9.0 onboarding/dashboard screenshots, and a truth pass across README/SECURITY/WebChat/Docker docs; local model usage is framed as free (no bill-like cost pill) while paid API usage shows real spend.
>
> **Previously in v0.8.0:** MCP 2025-11-25 client (tasks/prompts/resources/Streamable HTTP), ClarifyPrompt upstream watch, durable webchat notifications + scheduler reliability, offline voice channel (beta), and security hardening. [CHANGELOG →](CHANGELOG.md)

---

## Why AI Butler

Your AI should work wherever you are — your phone, your terminal, your smart home, your team chat. It should remember what you told it last week. It should coordinate complex tasks across multiple agents. And it should be **yours** — self-hosted, private, extensible, auditable.

**That's AI Butler.**

|   | What makes it different |
|---|---|
| 💬 **Works everywhere you chat** | 12 channels — Telegram, WhatsApp, Slack, Discord, Teams, Google Chat, LINE, IRC, web chat, terminal, custom webhook, Nostr (web chat + terminal are production-ready; the other 10 are in beta — see the release table below). One agent, shared memory, all platforms. |
| 🏠 **Smart home, safely** | A real Home Assistant integration: discover devices, control lights/climate, and gate anything that guards your home — locks, alarms, garage doors — behind confirmation + a PIN by default. Validated live against Home Assistant 2026.9.4. |
| 🧠 **Memory that actually works** | Knowledge graph + FTS5 full-text search + vector embeddings, fused with reciprocal rank fusion. Ask about something you mentioned weeks ago — it remembers. A core strength of AI Butler: your memory stays local, is yours, and is never LLM-summarized. |
| 🤖 **Any AI model** | Claude, GPT, Gemini, Grok, or fully local via Ollama, LM Studio, vLLM, Groq, DeepSeek. Bring your own key, swap models per-task, or run entirely offline. |
| 🔗 **Agent ecosystem hub** | [Google A2A v2](https://github.com/google/A2A) (beta — handler works, conformance suite pending). Built-in MCP client + MCP server. Subprocess bridges for wrapping any CLI tool. |
| 🛡️ **Security-first** | Capability-gated tools with a full audit trail, RBAC, FIDO2/WebAuthn, OIDC SSO, WASM plugin sandbox, SSRF protection, shell allowlisting. Verified by repeated internal security review passes (an external audit is planned for v1.0). |
| 🖥️ **Clean built-in web UI** | 7-panel sidebar dashboard — chat, home, memories browser, connected apps, missions, spending, settings. No framework, no build step, embedded in the binary. |
| 💾 **Self-hosted & private** | Single Go binary. Your data stays on your machine. Runs from Raspberry Pi to cloud. Zero telemetry unless you explicitly opt in. |
| 🌍 **Open source** | Apache 2.0 licensed (patent grant included). 2,403 tests. 147 packages. Zero CVEs (`govulncheck` verified). |

---

## What's in this release

**We're shipping honest labels instead of marketing.** Here's exactly what's production-ready, what's beta (works but needs community testing), and what's on the roadmap next:

### ✅ Production-ready (v0.1 → v0.9)

| Feature | Status |
|---|---|
| **Agent loop** with streaming, tool calls, capability gating | `ready` |
| **Memory system** — FTS5 + knowledge graph + vector embeddings + hybrid search | `ready` |
| **Claude integration** (Anthropic API) | `ready` |
| **Ollama integration** (local models + embeddings, auto-detected) | `ready` |
| **Ollama Cloud** (OpenAI-compatible, `base_url: https://ollama.com`, validated end-to-end with hosted models like `glm-5.3` on a 50-test QA suite) | `ready` |
| **Web chat interface** — 7-panel sidebar, streaming, file upload, voice upload, responsive, dark mode | `ready` |
| **Terminal REPL** — interactive, streaming, slash commands, session resume | `ready` |
| **Scheduler** — natural language → cron, persistent, reliable, durable notifications, stale-run guard | `ready` |
| **Cost tracking** — per-model, per-session, live dashboard | `ready` |
| **MCP client** — external MCP servers over stdio or Streamable HTTP; 2025-11-25 tasks, prompts, resources, pagination, live tool refresh, and upstream watch. See [docs/mcp/COMPATIBILITY.md](docs/mcp/COMPATIBILITY.md) | `ready` |
| **Vault** — credential storage with OS keyring integration | `ready` |
| **Capability engine** — per-tool permissions + audit trail | `ready` |
| **SQLite database** — 79 tables, 24 migrations, WAL mode | `ready` |
| **Config system** — Three Tiers (Settings / Configurations / Options) + BUTLER.md project files | `ready` |
| **File + shell + git tools** — capability-gated, sandboxed | `ready` |
| **Single-binary distribution** — zero CGO, cross-compiles to any Go platform | `ready` |

### 🟡 Beta — code complete, needs real-world validation (v0.9)

We wrote the code and it compiles + passes unit tests, but we haven't put these through end-to-end production use with real third-party APIs. **We'd love your help testing these.** Open an issue if you hit anything.

| Feature | Status | Help us test |
|---|---|---|
| **Telegram channel** (Bot API) | `beta` | [#test-telegram](../../issues/new?labels=beta&title=Telegram+test+report) |
| **Slack channel** (Bolt SDK) | `beta` | [#test-slack](../../issues/new?labels=beta&title=Slack+test+report) |
| **Discord channel** (Gateway) | `beta` | [#test-discord](../../issues/new?labels=beta&title=Discord+test+report) |
| **WhatsApp channel** (Meta Cloud API) | `beta` | [#test-whatsapp](../../issues/new?labels=beta&title=WhatsApp+test+report) |
| **Microsoft Teams, Google Chat, LINE, IRC, Nostr, custom webhook** | `beta` | [#test-channels](../../issues/new?labels=beta&title=Other+channel+test+report) |
| **OpenAI GPT + Azure OpenAI** | `beta` | — |
| **Google Gemini** | `beta` | — |
| **xAI Grok** | `beta` | — |
| **LM Studio / vLLM / Groq / DeepSeek** (OpenAI-compatible) | `beta` | — |
| **Multi-agent swarm orchestration** — engine runs, first cookbook example coming | `beta` | [#swarm-feedback](../../issues/new?labels=beta&title=Swarm+feedback) |
| **A2A v2 protocol compliance** — handler works, conformance suite pending | `beta` | [#a2a-interop](../../issues/new?labels=beta&title=A2A+interop+report) |
| **MCP server mode** (exposing Butler's tools to other MCP clients) | `beta` | [#mcp-server-test](../../issues/new?labels=beta&title=MCP+server+test) |
| **WASM plugin sandbox** (Extism runtime) — runtime ready, sample plugins coming | `beta` | [#plugin-feedback](../../issues/new?labels=beta&title=Plugin+feedback) |
| **Editor extension API** — `/api/vscode/{ask,explain,fix,tests}` endpoints ship in the webchat; the scaffold extension talks to them through the full agent pipeline. Requires a bearer token (see Security) | `beta` | — |
| **OIDC SSO** (Auth0, Okta, Keycloak, Authelia, ZITADEL) | `beta` | [#sso-test](../../issues/new?labels=beta&title=OIDC+test) |
| **FIDO2 / WebAuthn** (hardware security keys) | `beta` | — |
| **TOTP 2FA** | `beta` | — |
| **RBAC** (admin/user/viewer/agent roles) | `beta` | — |
| **LAN mode + mDNS discovery** | `beta` | — |
| **Subprocess bridges** (ffmpeg, Aider, Continue, any CLI) | `beta` | — |
| **Smart home via Home Assistant** — real HA adapter shipped: REST API discovery, service-call mapping, three-tier safety (sensors auto-read, comfort logged, **locks/alarms PIN-gated by default**). Set `configurations.iot.adapter: homeassistant` + `ha_url`, then `aibutler vault set homeassistant_token <token>`. Validated live against HA 2026.9.4 | `beta` | [#ha-adapter](../../issues/new?labels=beta&title=Home+Assistant+adapter) |
| **Fact quality & correction** — per-fact provenance/confidence, contradictions supersede with a review queue, true deletion cascades to everything derived, Memories panel actions | `beta` | — |
| **Scored core memory** — the always-in-context fact set picked by pinning, importance, usage, and recency within a token budget (revert with `core_memory_selection: recency`) | `beta` | — |
| **File checkpoints & undo** — pre-images captured before agent file edits, `checkpoint.list`/`checkpoint.restore`, integrity-checked, retention janitor | `beta` | — |
| **Repeat-call circuit breaker + verify hooks** — identical-call loops get an advisory; configured checkers run after file edits and feed real results back | `beta` | — |
| **Internal eval harness** (`aibutler eval`) — deterministic benchmark suite through the real agent loop; unit-mode baseline green in CI, live-mode baseline published in [docs/eval/BASELINE.md](docs/eval/BASELINE.md) | `beta` | — |
| **Self-authored skill proposals** (opt-in `skill_synthesis.enabled`) — grounded successes distilled into staged skills; approval is always an explicit human action; effectiveness unmeasured until compared with the eval harness | `beta` | — |
| **Idle-time reflection cycle** (opt-in `reflection.enabled`) + per-schedule capability profiles — nightly deterministic maintenance report; scheduled jobs can declare a strict capability subset | `beta` | — |
| **Per-profile memory banks** — background workers read/write isolated memory by default | `beta` | — |
| **Whisper STT** (local + cloud) | `beta` | — |
| **Offline voice** — wake word ("hey butler"), local STT (command or OpenAI-compatible endpoint), system TTS, and a voice channel routed through the normal agent loop. Refuses cloud STT for wake listening. See [docs/voice/OVERVIEW.md](docs/voice/OVERVIEW.md) | `beta` | [#voice-test](../../issues/new?labels=beta&title=Voice+test) |
| **Piper TTS** (local, CPU-only) | `beta` | — |

### ✨ Computer control — shipped across v0.2 → v0.5

The theme of releases 0.2 through 0.5: **AI Butler can act on your computer**. Native
OS scripting on every major platform, vision input on every major
adapter, and a mission engine for goals that take more than one turn —
now cross-platform through Tier 3 (accessibility trees) and Tier 4
(screen capture + input) on macOS, Linux, and Windows.

| Feature | Status | What it does |
|---|---|---|
| **Native OS scripting** — `shell.applescript` (macOS), `shell.dbus` (Linux), `shell.shortcuts` (Apple Shortcuts), plus the existing `shell.powershell` (Windows) | `ready` | Drive Mail, Calendar, Music, Notification Center, MPRIS players, etc. without vision-driven UI clicking. |
| **Cross-OS dispatcher** — `shell.script` | `ready` | Agent provides per-OS payloads; dispatcher routes by `runtime.GOOS`. |
| **Vision input on Ollama vision / GPT-4o / Claude** — new `agent.Image` field with base64 + URL sources | `ready` | Verified end-to-end against `qwen3-vl:8b` and Claude image API. |
| **Mission engine** — persistent state machine, supervisor + worker agents, reliable-bus orchestration, `aibutler mode mission` runtime, dashboard backend | `ready` | Long-running goals with audit trail, pause/resume/cancel, LLM-backed task execution. See [docs/agents/MISSIONS.md](docs/agents/MISSIONS.md). |
| **Clipboard tool** — `clipboard.read` / `clipboard.write`, cross-platform | `ready` | Privacy: read records byte-count only, never content. |
| **`wait.until` primitive** — file_exists / process_running / port_open / http_ready / duration | `ready` | Block until real-world readiness instead of racing UIs. |
| **`cost.forecast` tool** | `ready` | Pre-action token + USD estimate for a planned model call. |
| **macOS permission wizard** — `permissions.check` | `ready` | Probes Automation + Screen Recording, deep-links to Settings panels. |
| **Just-in-time credential broker** — `vault.request` | `ready` | Default-deny credential issuance with audit trail. |
| **Action recording** — fine-grained `actions` audit log with credential redaction | `ready` | Every native-script call logged with target, payload (redacted), duration, result. |
| **AppleScript target-app allowlist** — `tell:Mail`, `tell:Music*`, `tell:*` | `ready` | Finer-grained safe defaults than bare-verb allowlisting. |

### 🔜 On the roadmap (v0.9+)

| Feature | Target |
|---|---|
| **Mid-mission user-confirmation prompts** (today: manual `mission.interrupt action=pause`) | v0.9 |
| **Hosted demo** (`demo.aibutler.dev`) | v0.9.x |
| **Plugin marketplace** with sample plugins | v0.9 |
| **Image generation** — Flux, Stable Diffusion, DALL-E via official APIs | v0.9 |
| **Advanced TTS** — ElevenLabs adapter | v0.9 |
| **Internet mode** with autocert + password + TOTP | v0.9 |
| **PWA** (installable web app) | v0.9 |
| **Homebrew formula** | v0.9 |
| **14-language i18n** (full Arabic RTL, CJK, etc.) | v1.0 |
| **Video generation and advanced creative tools** | Later |
| **External security audit** + bug bounty program | v1.0 |

*Already shipped across v0.2 → v0.8: LLM-driven mission replanning, parallel step dispatch, the 3-level manager hierarchy, Tier 3 accessibility trees, Tier 4 vision + input on macOS/Linux/Windows, (v0.6.0) the Home Assistant adapter with PIN-gated safety, (v0.7.0) routines + hybrid local/cloud routing, and (v0.8.0) MCP 2025-11-25, ClarifyPrompt watch, durable notifications, and offline voice. (v0.9.0) one-command `aibutler up` with local Ollama/model provisioning, browser onboarding, default-on local auth, signed `get.aibutler.dev` installers, user-level service auto-start + verified self-update, and the optional Docker Compose bundle with signed multi-arch image.*

**Want to help push a feature from beta → ready, or from roadmap → beta?** [Open an issue](../../issues/new) or [start a discussion](../../discussions). This project thrives on contribution.

---

## Quick Start

### Install

```bash
# Signed one-line installer (macOS / Linux): verifies the cosign signature
# and SHA-256, installs a user-local binary (no sudo), and runs `aibutler up`
curl -fsSL https://get.aibutler.dev | sh

# Windows PowerShell
irm https://get.aibutler.dev/install.ps1 | iex

# Or clone + build from source (Go 1.27+)
git clone https://github.com/LumabyteCo/aibutler.git
cd aibutler
CGO_ENABLED=0 go build -o aibutler .
sudo mv aibutler /usr/local/bin/

# Or with Docker
docker pull ghcr.io/lumabyteco/aibutler:latest
```

### Configure

```bash
# Add your AI model API key (choose one)
aibutler vault set anthropic_api_key sk-ant-...
# Or: aibutler vault set openai_api_key sk-...
# Or: aibutler vault set gemini_api_key AIza...
# Or use Ollama (no key needed): just install and run Ollama

# Run the setup wizard
aibutler setup
```

### Run

```bash
# One-command start: provision local models (if needed), start WebChat, open the browser
aibutler up

# Optional: run through the Docker Compose bundle instead of the native binary
# (requires Docker + Compose v2; image is published and cosign-signed on releases)
aibutler up --docker

# Or start all configured channels + scheduler yourself; prints a handoff link
aibutler run

# Or use the interactive terminal REPL
aibutler repl

# Optional: auto-start at login (systemd --user / LaunchAgent / Windows Task Scheduler; no sudo)
aibutler service install

# Verify and install the latest signed release with rollback on failure
aibutler update

# Loopback WebChat requires the handoff link printed in the terminal (or run `aibutler status`)
```

### Connect your smart home (optional — beta)

```bash
# Home Assistant: create a long-lived token (Profile → Security),
# store it, point the config at your instance, and set a safety PIN
# for tier-3 devices (locks, alarms, garage doors).
aibutler vault set homeassistant_token YOUR_HA_TOKEN
aibutler iot set-pin

# ~/.aibutler/config.yaml
# configurations:
#   iot:
#     adapter: homeassistant
#     ha_url: http://homeassistant.local:8123
#     safety_control_enabled: true   # grants the capability; PIN still required per call
```

Then just talk to it: *"list my smart home devices"*, *"turn off the kitchen
light"*, *"unlock the front door"* — Butler demands the PIN for anything
that gates entry to your home, by default. And say **"Goodnight"** — one
word runs the whole house (lights off → doors locked → temperature set),
with the same PIN gates inside the routine.

### Connect a messaging channel (optional — beta)

```bash
# Telegram
aibutler vault set telegram_bot_token YOUR_BOT_TOKEN

# Slack
aibutler vault set slack_bot_token xoxb-...
aibutler vault set slack_app_token xapp-...

# Discord
aibutler vault set discord_bot_token YOUR_TOKEN

# WhatsApp
aibutler vault set whatsapp_access_token YOUR_TOKEN
aibutler vault set whatsapp_phone_number_id YOUR_PHONE_ID
```

**All channel adapters are beta.** Tell us how they work — it's the fastest way to push them to `ready`.

---

## Architecture

```
                              User
                                │
     ┌──────────────────────────┼──────────────────────────┐
     │                          │                          │
   Web UI                  Terminal REPL              Messaging
  (built-in)                                     (Telegram, Slack,
                                                  Discord, WhatsApp,
                                                   Teams, LINE …)
     │                          │                          │
     └──────────────────────────┼──────────────────────────┘
                                │
                       ┌────────┴─────────┐
                       │    AI Butler     │
                       │                  │
                       │   Agent loop     │ ←── Capability engine
                       │   Memory         │     + Audit trail
                       │   Scheduler      │
                       │   Swarm (beta)   │
                       │   Plugins (WASM) │
                       │                  │
                       └────────┬─────────┘
                                │
       ┌────────────────────────┼────────────────────────┐
       │                        │                        │
    A2A v2               MCP (client + server)     Subprocess
    (agent-to-agent)     (external tool servers)   bridges
```

### Key Numbers

| Metric | Value |
|--------|-------|
| Tests (passing, race-free) | **2,403** |
| Go packages | **147** |
| SQLite tables | **79** |
| Database migrations | **24** |
| Internal security audit passes | **59** |
| CVEs (`govulncheck` verified) | **0** |
| External Go dependencies | **12 direct** |
| CGO required | **No** |
| Channels wired | **12** (2 ready: web chat + terminal; 10 beta) · Offline voice channel (beta) · Smart home adapter: **Home Assistant (beta, live-validated)** |
| AI providers wired | **6+** (Claude + Ollama ready, others beta) |

---

## Security

AI Butler is built with a security-first architecture:

- Repeated internal security review passes (59 to date) surfaced 74 findings; 70+ are fixed and the rest are tracked for v1.0
- **Capability engine** with per-tool granular permissions and audit logging
- **RBAC** (`admin`, `user`, `viewer`, `agent` roles) with OIDC SSO and FIDO2/WebAuthn (beta)
- **SSRF protection** blocking private/internal IP ranges
- **WASM plugin sandbox** (Extism) — plugins can't access filesystem or network without declared grants
- **Shell command allowlisting** — first-command allowlist plus argument guards (`find -exec`/`-delete`, redirections and shell metacharacters are rejected; `env` is excluded) on an in-process POSIX interpreter. **Not an OS sandbox**: `unshare`/`sandbox-exec` wrappers exist in the tree but are **not** wired into `shell.exec`, so treat shell grants as user-level access and prefer the read-only defaults. JXA is disabled unless `configurations.security.applescript.allow_jxa` is true
- **Webhook signature verification** — the custom webhook channel verifies HMAC-SHA256 (or a bearer token); provider verifiers are implemented for Telegram secret tokens, Slack HMAC-SHA256, and Discord Ed25519
- **Local auth on by default** — every loopback WebChat launch prints a per-run handoff link (`/auth/handoff?code=…`) that sets an `HttpOnly; SameSite=Strict` session cookie. Browser routes, `/ws`, `/upload`, and `/api/dashboard/` reject unauthenticated requests, and `Host` headers are validated against loopback names. `/mcp/v2`, `/api/vscode/`, and the onboarding wizard (`/api/setup/`) accept either the session cookie or `Authorization: Bearer <token>` (`butler_http_token`, generated on first run and stored in the vault: `aibutler vault get butler_http_token`), require `Content-Type: application/json` on POST, and reject cross-origin browser requests. Setup mutations close (`410 Gone`) after onboarding completes. Loopback WebSockets enforce an origin allowlist instead of accepting any origin.
- **Bounded strict JSON decoding** — local JSON APIs (MCP v2, A2A, dashboard, editor endpoints) cap requests at 1 MiB and reject trailing data; upstream model responses are capped at 16 MiB
- **Transport policies** — Home Assistant and A2A peer URLs validate scheme and host; plain HTTP to public hosts is refused when bearer tokens would be sent
- **Rate limiting** on authentication attempts and the A2A server (100 req/min per IP), plus per-capability sliding-window limits
- **Docker Compose bundle (optional)** — `aibutler up --docker` writes a self-contained Compose bundle (loopback-published port, persistent `/data` volume, handoff auth + host guard, encrypted vault passphrase) and `aibutler stop` stops it; release tags also publish a cosign-signed multi-arch `ghcr.io/lumabyteco/aibutler` image
- **Service auto-start & signed self-update** — `aibutler service install` configures a user-level login service (systemd --user, LaunchAgent, or Windows logon task; no sudo); `aibutler update` verifies the cosign signature and SHA-256, then replaces the binary atomically with rollback if the new binary fails verification
- **Signed releases** — tag-driven release workflow signs `checksums.txt` with keyless cosign (Sigstore bundle) and generates SLSA build provenance attestations for archives, SBOMs, and checksums; `get.aibutler.dev` installers verify both the signature and archive SHA-256 before installing a user-local binary (no sudo)
- **Zero CVEs** — `govulncheck` verified clean
- **Responsible disclosure** — see [SECURITY.md](SECURITY.md)

**Note:** The audit is internal. An external third-party audit + bug bounty program is planned for v1.0. [Help us prepare.](../../discussions)

---

## Deployment

### Docker

```bash
docker compose up -d
# With Ollama (fully local AI, no API key needed):
docker compose -f docker-compose.ollama.yml up -d
# Full stack (AI Butler + Ollama + Home Assistant):
docker compose -f docker-compose.full.yml up -d
```

### Kubernetes

```bash
helm install aibutler deploy/helm/aibutler/
```

### systemd

```bash
sudo deploy/systemd/install.sh
```

### Raspberry Pi / ARM / RISC-V

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o aibutler .
# Transfer to Pi and run
```

---

## Configuration

AI Butler uses the **Three Tiers configuration system** so regular users don't drown in knobs but power users can tune everything:

| Tier | Audience | Example |
|------|----------|---------|
| **Settings** | Everyone | Language, active channels, AI model, monthly budget |
| **Configurations** | Power users | OAuth providers, swarm settings, bridge config, hooks |
| **Options** | Developers | Token limits, retry counts, timeout tuning |

```yaml
# ~/.aibutler/config.yaml
settings:
  language: en
  active_channels: [webchat, telegram]
  model: claude-sonnet-4-6
  cost:
    strategy: balanced
    monthly_budget: 25  # USD
```

Per-project overrides via `BUTLER.md` files (like `.cursorrules` but for AI Butler). See [docs/config/reference](https://docs.aibutler.dev/config/reference/).

---

## Contributing

**We're actively looking for community help to push features from beta → ready.** See [CONTRIBUTING.md](CONTRIBUTING.md) for the full guide.

**Highest-impact contributions right now:**

- 🧪 **Test a beta channel end-to-end** with your own credentials and file a report
- 📝 **Write a sample WASM plugin** for the marketplace
- 🤝 **Connect a real A2A v2 peer** and verify interop
- 🏠 **Test the Home Assistant adapter** against your real HA instance — the tier-3 PIN-gated lock flow is live; reports push it from beta → ready
- 🔌 **Test the VS Code extension** — the `/api/vscode` endpoints ship with it; try ask/explain/fix/tests on a real codebase
- 🌐 **Translate the web UI** to your language
- 🧑‍💻 **Build a VS Code or JetBrains extension** against the dashboard API
- 🪄 **Build the multi-agent swarm cookbook** — show off what swarm can do

```bash
# Run tests
go test ./... -race

# Run security scan
govulncheck ./...

# Build
CGO_ENABLED=0 go build -o aibutler .
```

The landing page (aibutler.dev) and documentation site (docs.aibutler.dev)
live in [`website/`](website/) in this repository, built with Astro + Starlight
(`cd website && npm install && npm run build`). See
[CONTRIBUTING.md](CONTRIBUTING.md) for how docs changes flow to the site, and
[docs/RELEASING.md](docs/RELEASING.md) for the maintainer release checklist.

---

## License

Apache 2.0 — see [LICENSE](LICENSE). Includes explicit patent grant and retaliation clause, appropriate for AI agents that may interact with patented APIs and services.

---

## Links

- **Website:** [aibutler.dev](https://aibutler.dev)
- **Documentation:** [docs.aibutler.dev](https://docs.aibutler.dev)
- **FAQ:** [docs.aibutler.dev/faq](https://docs.aibutler.dev/faq/)
- **Discussions:** [GitHub Discussions](../../discussions)
- **Issues:** [GitHub Issues](../../issues)
- **Security:** [SECURITY.md](SECURITY.md)
- **Roadmap:** see [CHANGELOG.md](CHANGELOG.md)

---

<p align="center">
  Built with care by <a href="https://lumabyte.co">LumaByte Co</a> and contributors.<br/>
  <sub>AI Butler is an independent open-source project. Not affiliated with Anthropic, OpenAI, Google, or any AI model provider.</sub>
</p>
