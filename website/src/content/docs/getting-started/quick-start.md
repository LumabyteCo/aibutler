---
title: Quick Start
description: Get AI Butler running in one command — signed install, browser onboarding, and a tour of the web chat, memory, and dashboard.
---

AI Butler is a self-hosted personal AI agent. The fastest path is one signed
installer command, which starts a local loopback WebChat and opens a browser
onboarding screen.

> **Before you start:** you do not need Go for the one-line installer; you only
> need it if you choose to build from source. Local models are free (Ollama is
> provisioned automatically on the native path); a cloud API key is optional
> and can be added during onboarding.

## Step 1 — Install

The signed installer verifies the release's cosign keyless signature and
SHA-256 checksum, installs a user-local binary without sudo, and runs
`aibutler up`:

```bash
# macOS / Linux
curl -fsSL https://get.aibutler.dev | sh

# Windows (PowerShell 5.1+ / 7+)
irm https://get.aibutler.dev/install.ps1 | iex
```

The installer places `aibutler` at `~/.local/bin/aibutler` (or
`%LOCALAPPDATA%\Programs\aibutler\bin\aibutler.exe` on Windows) and prints a
PATH hint if needed. Prefer building from source? No CGO, no Docker, no
external database:

```bash
git clone https://github.com/LumabyteCo/aibutler.git
cd aibutler
CGO_ENABLED=0 go build -o aibutler .
```

**Verify:**

```bash
aibutler version
# aibutler v0.9.0
```

See [Installation](/getting-started/installation/) for manual release
verification (`cosign verify-blob`, `gh attestation verify`), auto-start at
login (`aibutler service install`), and `aibutler update`.

## Step 2 — Start and onboard

```bash
aibutler up
```

On a fresh data directory, `up`:

- detects an existing Ollama or starts/installs a user-level loopback Ollama
  (SHA-256 verified official release; no sudo),
- pulls a small tools-capable local chat model plus an embedding model from a
  filtered fallback catalog, and writes a minimal `config.yaml`,
- starts the WebChat instance on the first free port at/above `3377` (or
  `--port <n>`), waits for instance-verified health, and opens the browser at
  the one-time `/auth/handoff?code=…` link.

If model provisioning fails (for example offline), the UI still launches so
you can add a cloud API key in onboarding. The first launch shows the
onboarding screen:

![AI Butler onboarding overlay: model ready card showing the local Ollama model and embedding model, optional cloud API key form with provider selector, safe defaults checklist (WebChat only, read-only shell allowlist, L1 autonomy, smart-home safety controls off), and Start using AI Butler button](/screenshots/00-onboarding.png)

- **Your model** — live status of the local Ollama model (or cloud key
  presence), with a refresh action while a model is still being prepared.
- **Cloud API key (optional)** — Anthropic or OpenAI key stored in the
  encrypted vault; saving it reloads the model adapter immediately without a
  restart.
- **Safe defaults** — WebChat only, `allowlist` shell mode with the read-only
  starter set, `l1` autonomy (one turn at a time, capabilities still gated),
  and smart-home safety controls (locks/alarms/garages) off.

Click **Start using AI Butler** when ready. Onboarding completion is saved in
`config.yaml`, so later launches go straight to WebChat. You can also check
status, open the printed handoff link again, or stop the instance:

```bash
aibutler status      # version, PID, port, handoff link, log path
aibutler doctor      # redacted diagnostics (config, port, Ollama, instance)
aibutler stop        # stop this instance (and a managed Ollama child)
```

Optional: run AI Butler at login as a user-level service (systemd `--user`,
LaunchAgent, or Windows logon task; no sudo):

```bash
aibutler service install
```

## Step 3 — Your first chat

Open the handoff link printed by `up`/`status` if the browser did not open
automatically. Opening `http://localhost:3377` directly returns `401` by
default: the handoff link exchanges a per-run code for an `HttpOnly;
SameSite=Strict` session cookie. The sidebar has seven panels: Chat, Home,
Memories, Connected Apps, Missions, Spending, and Settings.

![AI Butler welcome screen with seven-panel sidebar (Chat, Home, Memories, Connected Apps, Missions, Spending, Settings), version v0.9.0 footer, a top-hat logo, 'What can I help you with?' heading, and six starter prompt cards in two rows](/screenshots/01-welcome-screen.png)

Click a starter card or type your own message. Starter prompts cover core
areas (morning briefing, remembering something, scheduling a task, exploring
files, querying memory, and inspecting capabilities).

Try:

> *Remember that my current project is Project Apollo — a local-first API
> gateway written in Go.*

Then ask:

> *What do you remember about my current project?*

![AI Butler chat panel showing a short conversation where the user asks Butler to remember Project Apollo as a local-first API gateway in Go, and Butler confirms and recalls it along with the user's preference for Go and TypeScript](/screenshots/08-first-chat.png)

The chat panel renders the recent conversation from local SQLite history
after a reload. When local models are used, the header shows no API cost pill
and the Home/Spending panels describe usage as on-device and free; a cloud
API cost pill appears only after paid API calls are made.

## Step 4 — Explore the dashboard

The remaining panels pull live data from the running instance.

### Home

![AI Butler Home panel with four live tiles (Memories saved 15, Conversations 6, Runs locally / On-device — no API charges, Connected Apps 1) and a Quick Actions row with four prompt shortcuts (Morning briefing, Set a daily reminder, Summary about me, Show skills)](/screenshots/02-home-dashboard.png)

- **Memories saved** — notes + people/things + active key facts
- **Conversations** — session count in the database
- **Runs locally / API spending** — local-only usage is framed as on-device
  with no API charges; cloud API totals appear only when a paid provider is
  used
- **Connected apps** — active messaging channels (Web Chat is active here)

### Memories

![AI Butler Memories panel showing mini-stats (4 notes, 7 people & things, 4 key facts), key-fact cards with category labels, pin/fix/forget actions, and recent numbered notes with source labels and relative timestamps](/screenshots/03-memories-panel.png)

- **Notes** — captured thoughts and notes stored in SQLite
- **People & things** — entities extracted from conversations into the
  knowledge graph
- **Key facts** — active claims with category, pin/fix/forget actions, and
  conflict review when a confident older fact is superseded

Everything is stored locally (SQLite FTS5 + knowledge graph + vector
embeddings) and searchable via hybrid recall. See
[Memory & Knowledge](/features/memory/) for the architecture.

### Connected Apps

![AI Butler Connected Apps panel showing Web Chat as the active channel with a Connected badge and an Add another grid linking to Telegram, WhatsApp, Slack, Discord, Microsoft Teams, and Custom channels](/screenshots/04-connected-apps.png)

Shows which messaging channels are running. Web Chat is always active on the
web UI; the "Add another" grid links to per-channel setup docs. The 10
messaging channels beyond Web Chat and the terminal REPL are **beta** — the
adapters are implemented and unit-tested, but community validation with real
credentials is ongoing. [Pick one to help test](/channels/overview/).

### Spending

![AI Butler Spending panel for local-only usage: big gradient card shows ~$2.13 would have cost on a hosted API — you spent $0 locally, a note says the estimate uses Claude Sonnet API rates and actual cost is $0 because inference runs on your machine, and the breakdown lists qwen3.5:2b-q8_0 with 478.0k tokens and 'Local · no API charge'](/screenshots/05-spending-panel.png)

Local model usage is never presented as a bill: it shows what the tokens
*would have cost* at Claude Sonnet reference rates next to the explicit $0
local cost. Paid cloud API usage shows actual per-model spend instead. Budget
alerts and monthly caps are configured in `config.yaml` / the Settings docs.

### Settings

![AI Butler Settings panel with Appearance (Theme Auto/Light/Dark buttons, Language selector), Welcome screen (Show again button), and About (Activity summary 6 conversations · 7 things saved · 4 notes, Version v0.9.0, Docs and GitHub links)](/screenshots/06-settings-panel.png)

Theme picker (Auto/Light/Dark), language selector (English / Arabic RTL),
welcome-screen reset, activity summary, running version, and links to docs and
GitHub.

## Example conversations — AI Butler at work

The walkthrough above shows the mechanics. This section shows **what daily
use looks like**: teach Butler once, then recall it in a fresh chat, schedule
recurring work, inspect real files, and ask what tools are available. The
screenshots below show a seeded demo workspace so the conversation examples
are reproducible; the UI, storage, and tool surfaces are the real product.

### 1. Teach Butler about you

> **You:** Please save these facts to long-term memory: I'm Sam Lee, a
> backend engineer in Berlin at Acme Co. I prefer Go for backend work and
> TypeScript for frontends. My current project is Project Apollo, an internal
> API gateway. My daily routine includes an 8am morning briefing, and I'm
> interested in MCP, A2A, and prompt optimization.

![AI Butler chat panel showing the user asking to save identity, location, role, project, preferences, routine, and interests, and Butler confirming what was saved across key facts, entities, and notes](/screenshots/getting-started/gs-01-memory-capture.png)

The assistant confirms what was stored and where across the local memory
layers. In the Memories panel you can review every item, pin important facts,
correct mistakes, or forget items permanently (with derived data cascading).

### 2. Prove memory persists in a new chat

Start a fresh chat (`+`) with no prior context and ask:

> **You:** New chat, no reminders: what do you remember about me?

![AI Butler fresh chat showing the assistant recalling the user's name, location, role at Acme Co, Project Apollo in Go, Go/TypeScript preferences, Ollama local models, MCP/A2A interests, and 8am briefing routine from local memory](/screenshots/getting-started/gs-02-memory-recall.png)

The new session has no carried-over context; the response comes from local
SQLite memory instead of a sliding chat window.

### 3. Schedule a daily briefing

> **You:** Every weekday at 8am, send me a briefing in web chat. Remind me of
> my top project, suggest one high-impact focus, and end with a short
> encouraging line. Set it up and confirm.

![AI Butler chat panel showing a confirmed Morning Briefing schedule with cron 0 8 * * 1-5, Web Chat channel, and a task description covering the top project, one high-impact focus, and an encouraging line](/screenshots/getting-started/gs-03-schedule-briefing.png)

The natural-language schedule becomes a cron expression persisted in SQLite.
Ask later to list, change, pause, or delete it in plain language.

### 4. Explore files from chat

> **You:** Take a look at `/tmp/aibutler-demo` and list the top 10 most
> recently modified folders with a one-sentence guess about what each is. Use
> your file tools — don't guess.

![AI Butler chat panel showing a numbered list of ten folders in /tmp/aibutler-demo with likely purposes (apollo-gateway, docs/plans, scripts, notes, experiments/mcp, infra, prompts, benchmarks, web, archive) and a closing summary that the user is actively building Apollo](/screenshots/getting-started/gs-04-explore-files.png)

File tools (`file.list`, `file.read`, `file.search`) are built in and
capability-gated; workspace boundaries and path checks apply. Prefer more reach
via the official [filesystem MCP server](https://github.com/modelcontextprotocol/servers/tree/main/src/filesystem)?
Add it under `configurations.mcp.servers` — see
[Integrate an MCP Server](/ecosystem/integrate-mcp/).

### 5. Ask what it can do

> **You:** Show me what you can do. Group your available tools by category
> with a one-line description of each category.

![AI Butler chat panel showing grouped tool categories: memory and knowledge, scheduling and tasks, files and code, shell and execution, web and browser, agents and protocols, smart home, voice and media, and data apps, with a closing note that every tool call is capability-gated and audited](/screenshots/getting-started/gs-05-introspect-tools.png)

The agent can introspect its live tool registry, which varies with configured
MCP servers, plugins, and channels. Every tool call is capability-gated and
written to the local audit trail.

## Why this matters

| What you didn't have to do | Why it matters |
|---|---|
| **Name a tool or API.** You said "remember this", "search your memory", "schedule a briefing", "explore my files", "show me what you can do." | Natural language is the interface; tool names are optional. |
| **Carry context across chats.** The second scenario opened a fresh session and still recalled the profile. | Memory is persistent in SQLite, not limited to a context window. |
| **Write cron syntax.** "Every weekday at 8am" became `0 8 * * 1-5`. | Automation is described in plain English. |
| **Leave the chat.** File and tool introspection examples run inside the same conversation. | Useful work happens in one place. |
| **Install a stack.** One signed binary, embedded SQLite, local Ollama optional. | No Postgres, Redis, Docker, or cloud account required for the default path. |

## Bonus — Dark mode

Click the ☾ button top-right (or set Theme → Dark in Settings) and everything
re-themes:

![AI Butler Home dashboard in dark mode with the same four live tiles and four Quick Actions on a dark background](/screenshots/07-home-dark-mode.png)

All panels, tiles, pills, chat bubbles, and the welcome screen have dark
variants. System preference detection is on by default; manual override
persists in localStorage.

## On mobile

![AI Butler mobile view at a 390x844 viewport: hamburger header, centered welcome heading, and vertically stacked starter prompt cards](/screenshots/09-mobile-welcome.png)

The web UI is responsive. On narrow viewports the sidebar collapses into a
hamburger drawer:

![AI Butler mobile view with the sidebar drawer open showing all seven navigation items and the v0.9.0 footer over a dimmed backdrop](/screenshots/10-mobile-drawer.png)

The layout works down to phone widths. For remote access, keep the default
loopback bind and use an SSH tunnel/reverse proxy (or configure a bind address
and authentication for LAN/internet deployments — see
[Web Chat](/channels/webchat/) and [Security](/security/model/)).

## What just happened

In a few steps you got:

- a **signed, user-local binary** (no sudo) with a verified release path,
- a **loopback WebChat** protected by the per-run handoff session cookie and
  Host guard,
- **first-run onboarding** with local model provisioning or an optional
  encrypted-vault cloud key,
- **long-term memory** using SQLite FTS5 + a knowledge graph + vector
  embeddings,
- a **seven-panel dashboard** with live memories, missions, and local-vs-API
  cost framing,
- optional **login auto-start** (`aibutler service install`) and **verified
  self-update with rollback** (`aibutler update`),
- **Apache 2.0 licensed** — self-hosted, single Go binary, zero CGO.

## What's next

- **[Installation](/getting-started/installation/)** — manual verification,
  Docker bundle (`aibutler up --docker`), auto-start, and updates
- **[Choose Your AI](/getting-started/choose-your-ai/)** — Claude, GPT,
  Gemini, Ollama, and local options
- **[Memory](/features/memory/)** — how the knowledge graph, FTS, and vector
  search work together
- **[Scheduling](/features/scheduling/)** — natural language → cron
- **[Connect a Channel](/channels/overview/)** — Telegram, Slack, Discord,
  WhatsApp, and more
- **[Security Model](/security/model/)** — capability engine, local auth,
  RBAC, plugin sandbox, audit trail
- **[Deploy](/deploy/docker/)** — Docker, Kubernetes, systemd, Raspberry Pi

## Troubleshooting

**`http://localhost:3377` returns `401 Unauthorized`.**
Open the handoff link printed by `aibutler up` (or `aibutler status`); it
exchanges the per-run code for the session cookie.

**"Model not ready yet" in onboarding.**
If Ollama is still starting/downloading, wait and click **Check again**, or
paste an Anthropic/OpenAI API key in the optional field and click **Save key**.
`aibutler doctor` reports Ollama reachability and runtime details.

**Port 3377 is in use.**
`aibutler up` automatically tries the next free port by default. Pass
`--port <n>` to choose one, or `aibutler stop` / `aibutler status`.

**Chat replies mention a provider error.**
Check the log at `~/.aibutler/aibutler.log` (or `aibutler doctor`). Cloud
provider errors are usually an invalid/expired key; inspect with
`aibutler vault get anthropic_api_key` (or re-enter it in onboarding) or use
the local model path.

**Something else?**
[Open an issue](https://github.com/LumabyteCo/aibutler/issues) with the output
of `aibutler version` and `aibutler doctor`. We read every one.
