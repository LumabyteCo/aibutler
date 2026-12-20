---
title: Web Chat
description: AI Butler's built-in web interface — 7-panel dashboard, streaming replies, file upload, voice input, dark mode, mobile responsive. Zero configuration, works out of the box.
---

**Web Chat is AI Butler's flagship channel.** It's one of the two channels marked `ready` (the terminal REPL is the other) — the remaining 10 channels (Telegram, Slack, Discord, WhatsApp, Teams, Google Chat, LINE, IRC, webhook, Nostr) are in beta pending real-world validation. `aibutler up` starts the loopback Web Chat and opens the browser with a one-time handoff link; plain `aibutler run` prints the same link.

This page is a visual tour. Screenshots use the seeded demo workspace described in the [Quick Start](/getting-started/quick-start/); the UI and data surfaces are real.

## Zero config

```bash
aibutler up
```

That's the entire native setup: local model provisioning (if needed), WebChat on the first free port at/above `3377`, and a browser handoff link. First launch shows onboarding in the browser (model status, optional cloud key, safe defaults). No API keys are required if you use the local Ollama path.

By default it binds to `localhost` on port 3377 and requires the per-run handoff session cookie; opening `http://localhost:3377` directly returns `401`. For remote access, keep the loopback bind and use an SSH tunnel/reverse proxy, or configure a bind address and authentication deliberately — see [Security](#authentication) below.

## The welcome screen — first impression

![AI Butler welcome screen with a top-hat logo, 'What can I help you with?' heading, tagline, and a 6-card grid of starter prompts (Morning briefing, Remember something, Schedule a task, Explore files, What do you know?, What can you do?)](/screenshots/01-welcome-screen.png)

When you first open the web chat, you land on the welcome screen with 6 starter prompt cards. Click any one and it pre-fills the input — or just type your own. The starters cover the core capability areas (memory, scheduling, file exploration, self-introspection) so new users see the breadth immediately without having to read docs.

The header pills at the top right show live state:

- **Butler** (blue) — the active persona name
- **API cost pill** (green, only shown after paid cloud API usage) — spend this period from `/api/dashboard/costs`; hidden for local-only runs because local models are free
- **connected** (green) — WebSocket connection status (flips to *connecting* / *offline* as the connection state changes)

## The 7-panel sidebar dashboard

The sidebar has seven panels. Click any one to switch views — the chat panel stays alive in the background so you never lose your conversation.

### 1. Chat (default)

Standard conversational interface with streaming token-by-token replies, file upload, voice upload, and natural-language prompting. Returns to the welcome screen when the conversation is empty; shows the message thread when you start chatting.

### 2. Home — at-a-glance dashboard

![AI Butler Home panel with 4 live tiles (Memories saved 15, Conversations 6, Runs locally / On-device — no API charges, Connected Apps 1) and a Quick Actions row with 4 prompt shortcuts (Morning briefing, Set a daily reminder, Summary about me, Show skills)](/screenshots/02-home-dashboard.png)

Four live tiles pulled from `/api/dashboard/stats` and `/api/dashboard/costs`:

- **Memories saved** — total count of notes, people, and key facts in the knowledge graph
- **Conversations** — how many sessions you've had
- **Runs locally / API spending** — local-only usage shows **On-device** with no API charges; a paid cloud provider shows real API spend instead
- **Connected apps** — how many messaging channels are active

Plus a **Quick Actions** row with four pre-written prompts that jump back to the Chat panel with the input pre-filled. Perfect for repeating common tasks (morning briefing, daily reminder setup, summary-about-me, etc.).

### 3. Memories — browse what Butler knows about you

![AI Butler Memories panel showing mini-stats (4 notes, 7 people & things, 4 key facts), key-fact cards with category labels, pin/fix/forget actions, and recent notes with source labels and relative timestamps, plus a tip hint with a 'Try it' inline link](/screenshots/03-memories-panel.png)

Shows the memory system's contents directly:

- **Mini-stats** — notes, people & things, active key facts
- **Key facts** — current beliefs with category, pin/fix/forget actions and conflict review when a newer statement replaces an older one
- **Recent notes** — cards with source label, timestamp, and content
- **Tip hint** — clickable "Try it" link that pre-fills a "remember this" prompt

This is the panel that makes the memory system tangible. Users can see exactly what the agent remembers about them and when it was learned. See [Memory & Knowledge](/features/memory/) for the full architecture.

### 4. Connected Apps — which channels are active

![AI Butler Connected Apps panel with Web Chat shown as active (green border + Connected badge) and 6 Add Another cards for Telegram, WhatsApp, Slack, Discord, Teams, and Custom Webhook linking to per-channel setup docs](/screenshots/04-connected-apps.png)

The "Active right now" section shows which channels are currently running. On a default install Web Chat is the only messaging channel active (the terminal REPL, the other `ready` channel, doesn't appear here), so you'll see one active card with a green "Connected" badge.

Below that, an "Add another" grid links to setup guides for the 10 beta channels: Telegram, WhatsApp, Slack, Discord, Teams, and a "Custom Webhook" card for any HTTP-capable platform. Each link opens the relevant docs page.

### 5. Missions — track long-running goals

The Missions panel gives a live view of the mission engine (`aibutler mode mission`) — long-running goals driven by supervisor, manager, and worker agents:

- **Mini-stats** — active, completed, and failed mission counts, plus total cost
- **Recent missions** — each mission with its current state, with a filter to include completed / failed / cancelled runs
- **Refresh control** — re-pulls from the `/api/dashboard/missions/*` endpoints on demand

If you're not running mission mode, the panel simply shows zero missions — it's ready the moment you create your first mission via the `mission.create` tool. See [Multi-Agent Swarm](/features/swarm/) for how mission mode relates to the other agent modes.

### 6. Spending — live cost tracking

![AI Butler Spending panel for local-only usage: big gradient card showing ~$2.13 would have cost on a hosted API — you spent $0 locally, a note that the estimate uses Claude Sonnet rates and actual cost is $0, and a breakdown row for qwen3.5:2b-q8_0 showing 478.0k tokens · ~$2.13 cloud equiv. and Local · no API charge](/screenshots/05-spending-panel.png)

Live per-model usage/cost breakdown:

- **Big gradient card** — actual paid API spend, or for local-only usage the cloud-equivalent estimate with an explicit **$0 local** label
- **Per-model list** — each model you've used, with total tokens and either actual API cost or "Local · no API charge"
- **Local note** — explains which reference rates were used and that actual local cost is $0

The update is debounced so it doesn't jitter on every token, but it feels real-time on any practical model call.

### 7. Settings — theme, language, activity

![AI Butler Settings panel with three sections: Appearance (Theme Auto/Light/Dark, Language EN/AR), Welcome Screen (show again button), and About (Activity stats '6 conversations · 7 things saved · 4 notes', Version v0.9.0, Docs and GitHub links)](/screenshots/06-settings-panel.png)

Three grouped sections:

- **Appearance** — Auto/Light/Dark theme picker (Auto honors your system preference) and language selector (EN / AR with RTL support; 12 more languages planned)
- **Welcome screen** — "Show again" button to reset the welcome-screen dismissal
- **About** — Activity summary with consumer-friendly language ("10 conversations · 6 things saved · 1 notes"), version number, and links to docs + GitHub

Theme/language preferences are persisted in localStorage per-browser. Activity stats and version come from the running instance.

## Dark mode — first-class

![AI Butler Home dashboard rendered in dark mode with proper contrast for all tiles, cards, pills, and chat elements](/screenshots/07-home-dark-mode.png)

Every panel, tile, pill, chat bubble, and form element has a hand-tuned dark variant. Click the `☾` button top-right (or pick Dark in Settings) and the whole UI re-themes. System preference detection is on by default — your OS's light/dark setting controls the initial choice, and your manual override persists in localStorage.

## File upload

Drag and drop any file into the chat input — or click the 📎 paperclip icon — and it's uploaded before the next message sends.

Out-of-the-box support:

- **Images** (JPEG, PNG, WebP, GIF) — passed to vision-capable models
- **Documents** (PDF, DOCX, TXT, Markdown) — extracted and indexed into memory
- **Audio** (MP3, WAV, OGG, M4A) — transcribed via the configured STT provider
- **Spreadsheets** (CSV, XLSX) — parsed into structured data
- **Archives** (ZIP, TAR) — listed and optionally extractable

The `configurations.web.max_upload_size_mb` setting controls the per-file limit (default 20 MB).

## Voice input

The 🎤 microphone button (appears on the chat panel when available) uses the browser's `MediaRecorder` API to capture audio, streams it to the server, and the server transcribes via the configured STT provider (Whisper by default). The transcribed text is processed as a normal text message, so memory capture and tool calls work the same way as text input.

STT provider setup: [AI Services → Speech-to-text](/features/ai-services/).

## Mobile — responsive drawer

![AI Butler mobile view of the welcome screen at 390x844 viewport — header collapses, sidebar becomes a hamburger drawer, starter cards stack vertically](/screenshots/09-mobile-welcome.png)

The entire UI is mobile-responsive. On narrow viewports (≤900px) the sidebar collapses into a hamburger drawer that slides in from the left with a backdrop overlay:

![AI Butler mobile view with the sidebar drawer open, showing all 7 nav items and the brand header, over a dimmed backdrop of the main chat area](/screenshots/10-mobile-drawer.png)

Tap any nav item or the backdrop to close the drawer. All 7 panels work on mobile with the same functionality as desktop — no feature parity loss.

The web chat ships a PWA manifest, service worker, and home-screen icons (`beta`); use your browser's "Add to Home Screen" / "Install app" where served over localhost/HTTPS. Remote access should go through an SSH tunnel or a reverse proxy with authentication rather than exposing the loopback listener.

## Streaming and reconnection

Replies stream token-by-token via WebSocket — no polling, no full-page reloads, no "thinking…" spinners that hide progress. If the connection drops mid-stream:

- The connection pill flips to orange `connecting…` and tries to reconnect every 2 seconds
- If reconnection succeeds, the server's response buffer is replayed so you don't lose partial output
- If reconnection fails, a red `offline` pill appears and a polite message lands in the chat area

All of this is in `internal/webchat/static/chat.js` — ~730 lines of vanilla JS with no framework. Click "View Source" in your browser to read the entire client-side implementation.

## Authentication

Local-session auth is **on by default** for every loopback launch:

- `up`/`run`/`start` generate a per-run handoff token; the browser exchanges
  `/auth/handoff?code=…` for an `HttpOnly; SameSite=Strict` session cookie.
- WebChat, `/ws`, `/upload`, `/api/history`, and `/api/dashboard/*` reject
  requests without that cookie; `Host` headers are validated against loopback
  names to block DNS rebinding.
- `/mcp/v2`, `/api/vscode/`, and the onboarding API `/api/setup/` accept either
  the session cookie or `Authorization: Bearer <butler_http_token>` with JSON
  content-type and same-origin checks. Retrieve the token with
  `aibutler vault get butler_http_token`.
- Non-loopback binds (`bind_address: 0.0.0.0`) use the existing
  password/TOTP/RBAC/OIDC/WebAuthn beta surfaces documented in
  [Security Model](/security/model/). The Docker image defaults to
  `AIBUTLER_LOCAL_AUTH=1` and prints the handoff link in the container logs;
  the `aibutler up --docker` bundle also restricts Host headers to loopback
  because its port is published only on `127.0.0.1`.
- **OIDC SSO** — Auth0, Okta, Keycloak, Authelia, ZITADEL, Google Workspace
- **FIDO2 / WebAuthn** — hardware security keys (YubiKey, SoloKey, Apple Touch ID)

Full setup: [Authentication](/security/authentication/).

## Configuration

```yaml
configurations:
  web:
    port: 3377                    # default; change to any free port
    bind_address: localhost       # default; 0.0.0.0 to expose on your LAN
    max_upload_size_mb: 25        # per-file limit in MB
```

## Access

| Mode | How |
|---|---|
| **Localhost only** | Default `bind_address: localhost` + open `http://localhost:3377` |
| **LAN** | `bind_address: 0.0.0.0` + open `http://<your-ip>:3377` from any device on the network |
| **Internet** | Put behind nginx / Caddy / Traefik with TLS — see [VPS deploy guide](/deploy/vps/) |
| **Pair from phone** | LAN mode + open `http://<host-ip>:3377/qr` on the host and scan the QR code |

## Troubleshooting

**Page loads but no replies.** Check the browser console. WebSocket errors usually mean your reverse proxy isn't upgrading HTTP connections. For nginx, make sure `proxy_http_version 1.1`, `Upgrade`, and `Connection` headers are set. For Caddy, a simple `reverse_proxy localhost:3377` handles WebSocket automatically.

**File uploads fail at larger sizes.** Increase `max_upload_size_mb` in `config.yaml` and restart. If you're behind a reverse proxy, also bump that proxy's body size limit (`client_max_body_size 30M;` in nginx).

**Slow first-token latency.** Usually model-related, not web chat. Check which provider you configured in [Choose Your AI](/getting-started/choose-your-ai/). Ollama on low-end hardware and cloud models during peak hours are the most common causes.

**Connection pill stuck on "connecting"?** The WebSocket upgrade failed. Check `aibutler run` output for `webchat: listening on` — if the server isn't listening, review `configurations.web.port` for conflicts.

**Dark mode stuck on the wrong theme?** Clear localStorage: `localStorage.removeItem('theme')` in the browser console and reload. Or switch it explicitly in Settings → Appearance.

## Implementation notes (for the curious)

- **Server**: Go `net/http` for HTTP, [coder/websocket](https://github.com/coder/websocket) for WebSocket streaming
- **Static assets**: HTML/CSS/JS embedded via `//go:embed static/*` — no separate file server, everything ships inside the 18 MB binary
- **Frontend**: hand-written vanilla JS + CSS with no framework, no build step, no npm. Total: ~400 lines of HTML, ~370 lines of CSS, ~730 lines of JS
- **Streaming**: token-by-token via WebSocket messages; the server buffers the stream so reconnection can replay
- **Dashboard API**: 30+ JSON endpoints under `/api/dashboard/*` for panel data

All of this is in [`internal/webchat/`](https://github.com/LumabyteCo/aibutler/tree/main/internal/webchat). The total frontend is small enough to read in one sitting — we deliberately kept it framework-free so it's easy to fork, modify, or replace.

## Related

- [Quick Start with screenshots](/getting-started/quick-start/) — 5-minute walkthrough with 5 real conversation demos
- [Memory & Knowledge](/features/memory/) — the backend that powers the Memories panel
- [Authentication](/security/authentication/) — password, TOTP, OIDC, WebAuthn setup
- [VPS Deployment](/deploy/vps/) — how to expose web chat to the internet safely
