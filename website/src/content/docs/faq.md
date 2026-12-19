---
title: Frequently Asked Questions
description: Common questions about AI Butler — what it is, how it's different, installation, privacy, models, and contribution.
---

## The basics

### What is AI Butler?

AI Butler is a **self-hosted personal AI agent** that runs on your own machine. It works across every channel you chat on (web, terminal, Telegram, Slack, Discord, WhatsApp, etc.), remembers everything you tell it across all those channels, connects to any AI model (Claude, GPT, Gemini, or fully-local Ollama), and is extensible via WASM plugins. It's a single Go binary with no external dependencies.

**Your data stays on your machine** and **you own everything** — the binary, the database, the memory, the audit trail.

### Why self-host a personal AI assistant?

Because the value of a personal assistant grows with how much of your life you trust it with — and that trust is easiest to give when everything stays under your control:

- **Your data lives on your hardware.** Conversations, memory, and extracted facts sit in a local SQLite file you can back up, inspect, or delete.
- **You choose the model.** Claude, GPT, Gemini, Grok, or a fully-local model via Ollama — swap any time, no lock-in.
- **It works offline.** With a local model, zero external API calls.
- **It meets you on every channel.** Telegram, Slack, Discord, WhatsApp, web, terminal — one agent, one shared memory.
- **Memory is a first-class system.** Knowledge graph + full-text + vector search, not just a scrolling chat history.
- **It's open source (Apache 2.0) and free.** Your only cost is what your model provider charges — or nothing at all with local models.
- **It's extensible.** WASM plugins run in a sandbox with capabilities you explicitly grant.

### Is AI Butler just a chat UI for LLMs?

No. A chat frontend gives you a conversation window, file upload, and a model picker. AI Butler is a full **agent runtime**: memory with knowledge graph + vector search, scheduler, multi-channel message router, agent-to-agent protocol, plugin sandbox, cost tracking, RBAC, the works. If all you want is a chat window, a dedicated frontend is a fine tool — and it can coexist with AI Butler on the same machine.

### Is AI Butler a coding assistant?

It includes coding tools (file, shell, git, PR creation), but it's much broader — a personal assistant across many channels, with long-term memory, scheduling, smart home tooling, and more. If you already use a dedicated CLI coding tool, AI Butler can wrap it as a subprocess bridge so the two work together.

## Models and costs

### What AI models does AI Butler work with?

**Production-ready:**
- **Anthropic Claude** (direct API)
- **Ollama** (local, any model)
- **Ollama Cloud** (OpenAI-compatible, validated end-to-end)

**Beta (code ready, help us test):**
- **OpenAI GPT** + Azure OpenAI
- **Google Gemini**
- **xAI Grok**
- **LM Studio** (local, any model)
- **vLLM** (self-hosted, any model)
- **Groq** (fast inference)
- **DeepSeek**
- Any other **OpenAI-compatible** endpoint

### Can I run it fully offline?

**Yes.** Install [Ollama](https://ollama.com) on the same machine, pick a model like `llama3.2` or `qwen2.5`, and AI Butler will auto-detect it on startup. Memory embeddings will use a local model too (we default to `nomic-embed-text` via Ollama). **Zero external API calls.** Fully airgapped-capable.

### How much does it cost to run?

**AI Butler itself is free** — Apache 2.0 licensed, no telemetry, no paywall. Your only cost is whatever your AI model provider charges:

- **Claude Haiku:** ~$0.001 per message — basically free
- **Claude Sonnet:** ~$0.01 per message
- **GPT-4o:** ~$0.02 per message
- **Ollama / local:** **$0** (you pay your electric bill)

The built-in cost tracker shows you live spending per model in the web dashboard, and you can set a monthly budget with alerts.

### Does my data train anyone's model?

**No, not by default.** AI Butler stores everything locally in SQLite. When it calls a cloud model (Claude, GPT, etc.), the model provider receives the request but — per their APIs' data policies — API calls are not used for training unless you explicitly opt in with them. If you use Ollama locally, nothing leaves your machine at all.

## Privacy and security

### Does my data stay private?

**Yes, when self-hosted.** AI Butler:

- Stores everything in a local SQLite database on your machine
- Does not send telemetry unless you explicitly enable it (off by default)
- Only talks to the AI model provider you configure (or no one, if you use Ollama)
- Has no analytics, no phoning home, no hidden network calls
- The audit trail is local too — you can see every tool call in the web dashboard

### Is it secure?

AI Butler is built with a security-first architecture:

- **59 internal security audit passes** with 74 findings found and 70+ fixed
- **Capability engine** with per-tool granular permissions
- **RBAC** with admin / user / viewer / agent roles
- **OIDC SSO, FIDO2/WebAuthn, and TOTP 2FA** (beta)
- **SSRF protection** blocks private/internal IP ranges
- **WASM plugin sandbox** (Extism) — plugins can't touch filesystem or network without declared grants
- **Shell command allowlisting** with argument guards on an in-process POSIX interpreter (policy-level, not an OS sandbox; `unshare`/`sandbox-exec` wrappers are not wired into `shell.exec`)
- **Webhook signature verification** for the custom webhook (HMAC-SHA256/bearer) with provider verifiers for Telegram secret tokens, Slack HMAC-SHA256, and Discord Ed25519
- **Rate limiting** on authentication and A2A endpoints, plus per-capability sliding-window limits
- **Zero known CVEs** — `govulncheck` verified clean

An **external third-party audit** is planned for v1.0. Until then, all our audit passes are internal — we're transparent about that.

### How do I report a security vulnerability?

See [SECURITY.md](https://github.com/LumabyteCo/aibutler/blob/main/SECURITY.md). Please do not open a public issue for security-sensitive reports.

## Installation and deployment

### How do I install it?

Three commands:

```bash
git clone https://github.com/LumabyteCo/aibutler.git
cd aibutler && CGO_ENABLED=0 go build -o aibutler .
./aibutler vault set anthropic_api_key sk-ant-... && ./aibutler start
```

Then open `http://localhost:3377`. Full guide: [Installation](/getting-started/installation/).

### What platforms does it run on?

Any platform Go 1.26+ supports:

- **Linux** (x86_64, ARM64, ARMv7, RISC-V)
- **macOS** (Apple Silicon and Intel)
- **Windows** (x86_64, ARM64)
- **Raspberry Pi** (ARM64)
- **FreeBSD, OpenBSD, NetBSD**
- **Docker** and **Kubernetes** (Helm chart included)

Single Go binary, zero CGO, cross-compiles anywhere.

### Can I run it on a Raspberry Pi?

Yes, and it's a first-class use case. Low power, always-on, serves your whole household:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o aibutler .
# Transfer to Pi and run
```

See [Deploy on Raspberry Pi](/deploy/raspberry-pi/).

### Can I run it in Docker or Kubernetes?

Yes — a pre-built image is published on GitHub Container Registry, and the
repo ships a `Dockerfile`, three `docker-compose` variants, and a Helm chart:

```bash
# Pre-built image
docker pull ghcr.io/lumabyteco/aibutler:latest

# Or with compose, from the repo root:
docker compose up -d
# Or with Ollama baked in (fully local):
docker compose -f docker-compose.ollama.yml up -d
# Or the full stack (AI Butler + Ollama + Home Assistant):
docker compose -f docker-compose.full.yml up -d

# Kubernetes
helm install aibutler deploy/helm/aibutler/
```

### Does it need a database server?

**No.** AI Butler uses embedded SQLite. No Postgres, no MySQL, no Redis, no Elasticsearch. Everything is in one `.db` file that you can back up with `cp`. The whole point is **zero dependencies**.

### Can I use it on my phone?

Yes, in two ways:

1. **Through messaging channels** — connect Telegram or WhatsApp and chat with AI Butler from your phone's native messaging app. Same memory as your desktop web chat.
2. **Via the web UI** — enable LAN mode and open `http://your-machine-ip:3377` in your phone's browser. The UI is responsive and works great on mobile. (PWA install is on the roadmap.)

## Features

### How does its memory work?

AI Butler's memory is built on three layers that work together:

1. **FTS5 full-text search** — SQLite's built-in BM25 keyword search across every saved note, conversation, and extracted fact
2. **Knowledge graph** — entities (people, projects, places, decisions) and their relationships, stored in a relational table
3. **Vector embeddings** — semantic similarity via an embedding model (OpenAI, Ollama, or any OpenAI-compatible provider)

A **hybrid search** combines all three using Reciprocal Rank Fusion (RRF), so you get the best of exact-match, graph traversal, and semantic similarity in one query. Ask it "what did I tell you about Sarah last month" and it'll find the right thing even if you don't remember the exact words.

### Can it control my smart home?

**Beta today; full Home Assistant integration is on the roadmap.** The IoT tool interface is complete — `iot.sensor.read`, `iot.device.control`, `iot.safety.control`, `iot.device.list`, `iot.device.discover`, all with PIN safety gating for destructive actions (locks, gas valves, water valves). The adapter that connects to Home Assistant is still in the works.

Today you can test the whole flow with the built-in stub adapter (it returns mock data). When the HA adapter ships, all your existing flows keep working — the tool surface doesn't change.

Want to help finish the Home Assistant adapter? [Open an issue](https://github.com/LumabyteCo/aibutler/issues) — we'd love the help.

### Can I schedule reminders and recurring tasks?

**Yes, and this is a production-ready feature.** Just talk to AI Butler:

> You: every weekday at 8am, send me a briefing with weather, calendar, and overnight emails
>
> Butler: Scheduled "morning-briefing" (cron: 0 8 * * 1-5) — delivered to webchat

The agent converts natural language to a cron expression (with an optional LLM fallback for edge cases) and persists the schedule in SQLite so it survives restarts.

### Can it do voice input and output?

**Partially, today. The rest is on the roadmap.**

- **Voice input on messaging channels** (Telegram, Discord, Slack, WhatsApp) — ready. Just send a voice message, it's transcribed and processed.
- **Voice input in the web chat** — ready. Microphone button uploads audio through the browser MediaRecorder API.
- **Voice output** — Piper TTS (local, CPU-only) works in beta. An ElevenLabs adapter is on the roadmap.
- **Voice TUI mode** (`aibutler voice tui`) — not yet implemented. On the roadmap.
- **Wake word ("Hey Butler")** — requires a native companion app (Porcupine/Picovoice). Not yet scheduled for a release.

### What's this "agent ecosystem hub" thing?

AI Butler implements three open protocols for agent interoperability:

1. **Google A2A v2** (Agent-to-Agent) — external agents can call AI Butler's tools, and AI Butler can delegate to external agents. Beta: the handler works; the conformance suite is pending.
2. **MCP (Model Context Protocol)** — AI Butler is both a client (connects to external MCP servers like filesystem, memory, browser tools) **and** a server (beta — exposes allow-listed tools to MCP-compatible clients like Claude Desktop).
3. **Subprocess bridges** — wrap any CLI tool (ffmpeg, custom scripts, other agents' CLIs) as a first-class Butler tool with capability gating and safety.

This makes AI Butler a **hub** — it can coordinate work across every AI agent and tool you use, not just the ones built-in.

### Can I write plugins?

Yes — in **any language that compiles to WebAssembly**. Plugins run in an [Extism](https://extism.org) sandbox with zero filesystem/network access by default. You declare capabilities in a manifest, the host checks them, and the plugin can only do what you allowed.

The runtime is beta today. Sample plugins and a marketplace are on the roadmap. Want to write the first community plugin? [Start here](/features/plugins/).

## Contributing and community

### Is this really open source?

**Yes.** Apache 2.0 licensed. Full source on [GitHub](https://github.com/LumabyteCo/aibutler). Includes explicit patent grant and retaliation clause — appropriate for AI agents that may interact with patented APIs. You can use it commercially, fork it, modify it, redistribute it. No CLA required.

### Who's behind AI Butler?

AI Butler is developed by [LumaByte Co](https://lumabyte.co) and contributors. It's a genuine open-source project, not a loss-leader for a SaaS. We want it to succeed as a community-owned tool.

### Can I use it for commercial work?

**Yes.** Apache 2.0 is commercial-friendly. You can:

- Run AI Butler inside your company
- Build products that use AI Butler
- Offer AI Butler as a hosted service
- Sell commercial plugins

The only requirements are the standard Apache 2.0 conditions: preserve the copyright notice, note any changes, and include the license text.

### How do I contribute?

We're actively looking for community help. The highest-impact contributions right now:

- **Test a beta channel** (Telegram, Slack, Discord, WhatsApp…) with your own credentials
- **Write a sample WASM plugin** for the marketplace
- **Wire up a real Home Assistant adapter** (tool interface is ready)
- **Verify A2A v2 interop** with a third-party agent
- **Translate the web UI** to your language
- **Build editor extensions** (VS Code, JetBrains, Zed) against the dashboard API
- **Record a demo video** showing memory + scheduling + channels
- **Fix a bug** from the [issues list](https://github.com/LumabyteCo/aibutler/issues)

Full guide: [CONTRIBUTING.md](https://github.com/LumabyteCo/aibutler/blob/main/CONTRIBUTING.md).

### Is there a hosted version?

**Not yet.** A hosted playground (`demo.aibutler.dev`) is planned — it'll be a read-only demo instance with a rate-limited model key so people can try AI Butler without installing anything. **Your AI Butler instance will always be self-hosted** — we're not building a SaaS.

### Where can I ask questions?

- [GitHub Discussions](https://github.com/LumabyteCo/aibutler/discussions) — general questions, ideas, show-and-tell
- [GitHub Issues](https://github.com/LumabyteCo/aibutler/issues) — bugs and specific feature requests
- [Documentation](/) — this site has guides for every feature

### What about Windows / enterprise / compliance?

- **Windows:** builds and runs natively. Single Go binary, zero CGO, cross-compiles with one command.
- **Enterprise:** Apache 2.0 with patent grant, OIDC SSO, RBAC, capability audit trail, full configuration via YAML (GitOps-friendly).
- **Compliance:** audit log for every tool call, data classification tags on the roadmap, backup + encryption at rest supported.

If you're evaluating AI Butler for a larger deployment, [start a discussion](https://github.com/LumabyteCo/aibutler/discussions) — we'd love to hear your use case and help you get set up.

## Still have questions?

- [Read the full documentation](/getting-started/introduction/)
- [Ask on GitHub Discussions](https://github.com/LumabyteCo/aibutler/discussions)
- [Open an issue](https://github.com/LumabyteCo/aibutler/issues)
