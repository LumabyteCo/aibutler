# Quick Start

**End result:** AI Butler running locally, accepting messages via WebChat at `http://localhost:3377`.

## Prerequisites

- Go 1.27+

## Install

```bash
# Signed one-line installer (macOS / Linux; verifies cosign signature + SHA-256)
curl -fsSL https://get.aibutler.dev | sh

# Or build from source:
git clone https://github.com/LumabyteCo/aibutler.git
cd aibutler
CGO_ENABLED=0 go build -o aibutler .
```

## Verify

```bash
./aibutler version
# aibutler v0.2.0
```

## Setup

```bash
./aibutler setup
# Creates ~/.aibutler/config.yaml
# Asks which AI provider (Claude, GPT, Ollama)
# Stores your API key in the encrypted vault
```

## Start

```bash
./aibutler start
# AI Butler v0.6.0 starting...
# Scheduler started.
#
# WebChat: http://127.0.0.1:3377/auth/handoff?code=...
#
# Ready. Press Ctrl+C to stop.
```

Open the WebChat **handoff link** printed in the terminal in your browser. The link sets an `HttpOnly` session cookie; opening `http://localhost:3377` directly without it returns `401 Unauthorized` by default. (`aibutler status` reprints the link for a running instance.)

## What just happened

First run creates `~/.aibutler/` with:

| File | Purpose |
|------|---------|
| `config.yaml` | Your configuration |
| `aibutler.db` | SQLite database |
| `vault/` | Encrypted credential storage |

## Useful commands

```bash
./aibutler setup            # Show current settings
./aibutler config show      # Display full configuration
./aibutler cost status      # Check spending
./aibutler mode             # Show the current agent mode
./aibutler mode mission     # Opt into the mission engine runtime (v0.2)
./aibutler help             # List all commands
```

## Next steps

- [Setup](SETUP.md) -- configure language, model, and persona
- [Choose Your AI](CHOOSE-YOUR-AI.md) -- pick a model provider (Claude, OpenAI, Ollama)
- [Agent Modes](../agents/AGENT-MODES.md) -- including the v0.2 mission mode
- [Missions](../agents/MISSIONS.md) -- long-running goals with persistent state and audit trail (v0.2)
