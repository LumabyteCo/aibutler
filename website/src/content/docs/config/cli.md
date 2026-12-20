---
title: CLI Reference
description: Complete reference for AI Butler's command-line interface — all commands, flags, and live output examples.
---

The `aibutler` binary is more than a chat REPL. It's the full management
surface for the runtime: vault, configuration, costs, agents, schedules,
backups, plugins, MCP, voice, RBAC, and GDPR operations all live behind
subcommands. This page is the live, exhaustive reference — every command,
what it does, and an example of its actual output.

## Quick Start

```bash
aibutler              # Start AI Butler (channels + scheduler)
aibutler help         # Show all commands
aibutler version      # Print version
```

![aibutler help — full command listing](/screenshots/cli/cli-01-help.png)

## Commands

### `version`

Print the running version. Useful for bug reports.

```bash
$ aibutler version
aibutler v0.1.0
```

### `up`, `status`, `stop`, `doctor`, `service`, `update`

These commands cover the local one-command lifecycle. Loopback WebChat requires
the per-run handoff link printed by `up`/`run`/`status` (or set by
`/auth/handoff`), and the browser opens the first-run onboarding screen.

```bash
aibutler up                 # provision local Ollama/model if needed, start instance, open browser
aibutler status             # version, PID, port, handoff link, log path
aibutler stop               # stop the recorded instance
aibutler doctor             # redacted diagnostics (config, port, Ollama, instance)

aibutler service install    # user-level login auto-start (systemd --user / LaunchAgent / schtasks)
aibutler service status     # installed / enabled / active
aibutler service restart    # restart the installed service
aibutler service uninstall  # disable + remove the definition

aibutler update --check     # compare current vs latest signed release
aibutler update             # verify cosign signature + SHA-256, replace binary, rollback on failure
```

### `setup` and `config show`

`setup` shows the current configuration along with the path to your
config file (typically `~/.aibutler/config.yaml`). `config show` is the
same idea but groups output by the [Three-Tier
Configuration](/config/reference/) layers (Settings / Configurations /
Options).

![aibutler version + aibutler config show](/screenshots/cli/cli-02-version-config.png)

To change anything, edit the config file directly:

```bash
$EDITOR ~/.aibutler/config.yaml
```

### `start` (also: bare `aibutler`)

Start AI Butler with all enabled channels, the scheduler, and the agent
loop. Bind address and port come from `configurations.web` — defaults
to `localhost:3377`.

```bash
$ aibutler start
AI Butler v0.1.0 starting...
AI provider connected: Claude (claude-sonnet-4-6)
Scheduler started.
Channel started: webchat
LAN discovery started.

WebChat: http://localhost:3377
Dashboard: http://localhost:3377/api/dashboard/stats

Ready. Press Ctrl+C to stop.
```

### `repl`

Interactive terminal chat with streaming responses. See
[Terminal](/channels/terminal/) for the slash-command surface and
multi-line input details.

### `resume [ID]`

Resume a previous session. With no ID, opens an interactive picker;
with an ID, jumps straight back into that session's history.

### `vault` and `auth`

`vault` is for storing credentials in your OS keyring (Keychain,
GNOME Keyring, Windows Credential Manager). `auth` is the read-side
companion (`list`, `status`, `revoke`).

```bash
aibutler vault set <key> <value>     # Store
aibutler vault get <key>             # Read (echoes the value)
aibutler vault list                  # List stored keys (no values)
aibutler vault delete <key>          # Remove

aibutler auth list                   # Same as vault list
aibutler auth status                 # Health check on the keyring
aibutler auth revoke <key>           # Same as vault delete
```

![aibutler vault + auth + integrity](/screenshots/cli/cli-04-vault-auth.png)

Common keys to set up first:

```bash
aibutler vault set anthropic_api_key sk-ant-...
aibutler vault set openai_api_key sk-...
aibutler vault set telegram_bot_token <bot_token>
aibutler vault set slack_bot_token xoxb-...
```

### `cost`

Per-model spend tracking with a monthly budget envelope.

```bash
aibutler cost status                  # Current month + remaining + alert level
aibutler cost history                 # Spend trail
aibutler cost breakdown               # Per-model breakdown table
aibutler cost strategy                # Show current strategy
aibutler cost strategy <frugal|balanced|quality>
aibutler cost budget                  # Show current monthly budget
aibutler cost budget <amount-usd>
```

![aibutler cost: status + breakdown + strategy + budget](/screenshots/cli/cli-03-cost-tracking.png)

The `Alert` field in `cost status` follows budget thresholds — `info` at
50%, `warn` at 75%, `critical` at 90%, `over` past 100%. Local Ollama
models always cost $0 because no remote API is being charged.

### `mode [name]`

Show or switch the agent mode for the current installation.

```bash
aibutler mode                # Show current mode
aibutler mode auto           # Switch to auto (default)
aibutler mode single         # Force single-agent mode
aibutler mode mission        # Mission mode: long-running goals with supervisor/worker orchestration
```

`aibutler mode swarm|custom|multi` currently downgrades to `single` with a
log message — enable the `beta` [swarm orchestrator](/features/swarm/) by
setting `settings.agent_mode: swarm` in `config.yaml` instead.

### `agent`

Inspect agent runs (each user turn spawns one primary agent, optionally
with subagents).

```bash
aibutler agent list                       # Currently running + recent
aibutler agent status <id>                # Full state for one agent
aibutler agent history                    # Completed runs with cost + duration
```

### `skill`

Skills are model-agnostic prompt+capability bundles loaded into the
context when their trigger keywords match. Edit on disk in
`~/.aibutler/skills/`, or use the CLI:

```bash
aibutler skill list
aibutler skill enable <name>
aibutler skill disable <name>
```

### `mcp`

Two halves: serve AI Butler's tools to other MCP clients, or list what
tools you currently expose.

```bash
aibutler mcp tools                # List exposed MCP tools (with descriptions)
aibutler mcp serve                # Run MCP server over stdio (for Claude Desktop, etc.)
```

![aibutler mcp tools + mcp serve](/screenshots/cli/cli-05-mcp-tools.png)

To add an external MCP server (e.g. clarifyprompt-mcp, GitHub MCP,
filesystem MCP), edit `configurations.mcp.servers` in your config —
see [Integrate an MCP Server](/ecosystem/integrate-mcp/).

### `plugin`

Manage WASM plugins. The runtime is the
[Extism](https://extism.org/) sandbox; plugins must declare every
capability they need.

```bash
aibutler plugin install <path-or-url>
aibutler plugin list
aibutler plugin enable <name>
aibutler plugin disable <name>
aibutler plugin info <name>
aibutler plugin remove <name>
```

### `eval` (beta)

The internal benchmark harness: representative tasks with deterministic
checkers, run through the real agent loop in an isolated temp workspace.
Use it to judge changes to skills or heuristics by measured deltas
instead of impression.

```bash
aibutler eval run                    # Built-in suite, unit mode (deterministic, no model calls)
aibutler eval run --live             # Same suite against your configured model
aibutler eval run --suite <dir>      # A custom suite of task YAML files
aibutler eval list                   # Recent runs with pass counts
aibutler eval compare <base> <cand>  # Signed deltas between two runs of the same suite
```

Every run records the sha256 of the exact suite content it measured, so
results against different suite versions are visibly non-comparable. The
first published live baseline lives in the repo at `docs/eval/BASELINE.md`.

### `skills` (beta)

Review self-authored skill proposals. When enabled (opt-in,
`skill_synthesis.enabled`), successful multi-step work with a verified
outcome gets distilled into a *staged* skill. Nothing activates itself —
approval is always an explicit human action.

```bash
aibutler skills pending        # Proposals awaiting review
aibutler skills show <id>      # Print a proposal's full content
aibutler skills approve <id>   # Activate it (moves into the live skills dir)
aibutler skills reject <id>    # Discard it
```

Approved skills carry provenance (version, created-by, source session, a
content hash) and every activation lands on the audited change ledger.

### `memory`

Direct access to the memory store.

```bash
aibutler memory import <format> <file>  # Import history: claude | chatgpt | plaintext
aibutler memory reindex                  # Embed memory items missing a vector
aibutler memory digest [type]            # Generate a digest now (weekly | topic --topic=X | entity)
aibutler memory digests                  # List existing digests
```

Imports are idempotent (re-importing the same file skips duplicates) and
embed imported items in batches so semantic search covers them.

### `voice`

Pipeline status and provider listings. Configuration lives in the
config file — this command is read-only.

```bash
aibutler voice status              # STT + TTS provider + voice response mode
aibutler voice providers           # List available STT and TTS providers
```

A terminal voice mode (mic capture + playback) is on the roadmap.

![aibutler voice + backup commands](/screenshots/cli/cli-06-voice-backup.png)

### `backup`

Local backup management. Backups land at
`~/.aibutler/backups/aibutler-YYYYMMDD-HHMMSS.db`.

```bash
aibutler backup now                  # Create a fresh snapshot
aibutler backup list                 # All snapshots with size + timestamp
aibutler backup verify               # SQLite integrity check on each snapshot
aibutler backup export <path>        # Copy current DB to <path>
aibutler backup import <path>        # Verify a candidate file (you replace the live DB manually)
```

### `integrity`

End-to-end health check: SQLite `PRAGMA integrity_check` plus a vault
ping. Run after migrations or before publishing a backup.

```bash
$ aibutler integrity
Database integrity... OK
Vault health...      OK
```

### `user`

RBAC user management (multi-user installs only).

```bash
aibutler user create <username> <email> [role]   # role: admin | user | viewer | agent
aibutler user list
aibutler user assign <username> <role>
aibutler user roles                               # Show the permission matrix
```

Single-user installs don't need this — the default user is `admin`
and there's no auth gate on `localhost`.

### `gdpr`

Right-to-erasure operations.

```bash
aibutler gdpr delete-user <name>     # Remove all data for a user
aibutler gdpr export <user_id>       # Export everything for a user as JSON
aibutler gdpr purge <days>           # Purge audit/compliance logs older than <days> days
```

The `delete-user` operation cascades through every table that
references the user (sessions, memories, agent runs, schedules, etc.)
inside a single transaction.

### `cleanup`

Remove expired sessions (> 7 days idle by default).

```bash
aibutler cleanup          # Expired sessions only
aibutler cleanup --all    # Everything eligible, including recent sessions
```

---

## Where commands store data

All commands operate on `~/.aibutler/`:

```
~/.aibutler/
├── config.yaml           # Three-tier config — edited by hand
├── aibutler.db           # SQLite — sessions, memories, agents, schedules, costs
├── aibutler.db-wal       # Write-ahead log
├── aibutler.db-shm       # Shared memory
├── backups/              # Snapshots from `backup now`
├── plugins/              # Installed WASM plugins
└── traces/               # MCP and agent traces (when enabled)
```

The vault lives in your OS keyring outside this directory — it's never
written to disk in plaintext.

## Programmatic alternatives to CLI scripting

The CLI is interactive-friendly. For automation, use:

- **[A2A protocol](/ecosystem/a2a/)** — REST + SSE for cross-agent
  delegation
- **[MCP server mode](/ecosystem/mcp/)** — `aibutler mcp serve` exposes
  AI Butler as an MCP server for any compatible client
- **Dashboard JSON endpoints** at `http://localhost:3377/api/dashboard/*`
  — read-only, no auth on localhost
