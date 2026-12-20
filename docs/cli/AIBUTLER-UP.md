# `aibutler up` — One-command bootstrap design

Status: PR 1 foundation + PR 2 local model provisioning implemented.
Later PRs add the signed `get.aibutler.dev` installer, default-on auth
enforcement + browser onboarding, service auto-start, and the optional Docker
bundle.

## Goal

From a clean account, one command starts a working local WebChat and opens
it in the browser:

```bash
aibutler up
```

It is idempotent and safe to run repeatedly: if this user's instance is
already running it opens the existing UI; otherwise it bootstraps state,
starts the runtime, waits until the server answers as *this* instance, and
opens the browser.

## Command contract

```
aibutler up [--port auto|3377] [--no-open] [--model <name>] [--no-models]
aibutler status
aibutler stop
aibutler doctor
```

`up` flags:

| Flag | Default | Meaning |
|---|---|---|
| `--port auto` | `auto` | Prefer `web.port` (default 3377); if busy try the next free port up to 100 attempts; bind the first successful socket. |
| `--port <n>` | — | Use a specific port; fail with a clear message if it is busy. |
| `--no-open` | off | Never launch a browser; still print the clickable handoff URL. Browser launch is also skipped when stdout is not a TTY or when `SSH_CONNECTION` / `SSH_TTY` is set (prints an `ssh -L` tunnel hint instead). |
| `--model <name>` | `llama3.2:3b` | Local chat model to provision on a fresh data dir (custom models are checked for presence; curated defaults are digest-pinned). |
| `--no-models` | off | Skip Ollama detection/provisioning and config bootstrap (use an existing config or cloud provider). |

Environment overrides (read by `aibutler run`/`Bootstrap`, set by `up`):

| Variable | Meaning |
|---|---|
| `AIBUTLER_DATA` | Data directory (existing behaviour; default `~/.aibutler`). |
| `AIBUTLER_AUTO_PORT=1` | Bind-first auto-port mode for the WebChat listener. |
| `AIBUTLER_WEB_PORT=<n>` | Explicit WebChat port override for this run (does not edit config). |
| `AIBUTLER_INSTANCE_ID=<hex>` | Per-process instance identity returned in the `X-Aibutler-Instance` response header. |
| `AIBUTLER_HANDOFF_TOKEN=<hex>` | Per-run browser handoff secret for the local WebChat session cookie. |
| `AIBUTLER_OLLAMA_URL=<url>` | Ollama endpoint used by the instance (recorded in state for `doctor`/reuse). |
| `AIBUTLER_OLLAMA_PID=<pid>` / `AIBUTLER_OLLAMA_MANAGED=1` | Managed Ollama child started by `up`; `stop` terminates only managed instances. |

`up` re-executes the same binary with `run` in a detached child process,
redirecting child output to `<dataDir>/aibutler.log`. It waits for
`instance.json` + a matching-healthy response before opening the browser.

## State files

All runtime files live in the `0700` data directory; files that contain
runtime metadata are written `0600` with atomic temp-file + rename.

| File | Contents |
|---|---|
| `instance.json` | Running instance state (below). Removed on clean shutdown; stale files are detected by process/health checks. |
| `instance.lock` | Atomic `O_CREATE\|O_EXCL` single-instance lock containing the owner PID. Stale locks are cleared only when the PID is gone. |
| `aibutler.log` | Detached child stdout/stderr (redacted by the existing log writer). |
| `config.yaml` | Optional user config; unchanged by `up` in PR 1 (defaults already select `webchat` and `agent_mode: auto`). |

`instance.json` schema:

```json
{
  "version": "0.8.0",
  "instance_id": "<64 hex>",
  "pid": 12345,
  "bind": "127.0.0.1",
  "port": 3377,
  "url": "http://127.0.0.1:3377/",
  "handoff_token": "<64 hex, per-run>",
  "started_at": "2026-12-19T12:00:00Z",
  "ollama_url": "http://127.0.0.1:11434",
  "ollama_pid": 12346,
  "ollama_managed": false
}
```

The instance identity is also emitted as `X-Aibutler-Instance` on WebChat
responses. `instance.CheckHealth` requires status 200 **and** a matching
header, so a different process that happens to occupy the port cannot be
mistaken for this instance.

## Port allocation and single-instance lifecycle

- Port binding is **bind-first**: `webchat.Start` asks
  `instance.ListenAuto(bind, preferred, attempts)` which calls `net.Listen`
  for `preferred`, `preferred+1`, … until one succeeds and keeps that
  listener. There is no probe-then-close race.
- `CmdRun` acquires `instance.lock` before opening channels; a second run
  on the same data directory fails with "already running" (recovery: use
  `aibutler status` / `aibutler stop`).
- After channels start, `CmdRun` writes `instance.json` with the actual
  bound port and `up`'s instance ID/handoff token, and removes state/lock on
  shutdown.
- If `state.json` exists, `up` verifies it with `CheckHealth` (including
  instance ID). Healthy → reuse/open; unhealthy/stale → clean stale state
  and start fresh.

## Local auth handoff

Binding to `127.0.0.1` is not a user boundary on shared machines, and a
hostile web page can reach loopback services unless the browser origin is
controlled. PR 1 lays the handoff foundation; the default-on enforcement
for every launch is completed alongside the onboarding work.

- On launch the server receives a per-run `handoff_token` (256-bit random,
  never logged; stored only in the `0600` state file) and derives a session
  cookie value.
- The browser opens `http://127.0.0.1:<port>/auth/handoff?code=<token>`.
  The handler checks the code in constant time, sets
  `aibutler_session=<session>; Path=/; HttpOnly; SameSite=Strict; Max-Age=86400`
  and redirects `303` to `/` with `Referrer-Policy: no-referrer` so the code
  is not leaked to external links.
- Every WebChat route (index, static, `/ws`, `/upload`, `/api/history`, and
  mounted `/api/dashboard/`, `/api/setup/`, `/api/vscode/`, `/mcp/v2`) is
  wrapped by the local-session middleware when a handoff token is
  configured. `/healthz` remains open (only reports health) and carries the
  instance header; `/auth/handoff` is the only unauthenticated entry point.
- `Host` headers are validated against the bound address/localhost names
  (`localhost`, `127.0.0.1`, `::1`, or the configured bind address) to
  reject DNS-rebinding requests. Origin checks remain as implemented in
  `webchat.RequireLocalAuth` / WebSocket origin allowlist.
- Security invariants: no tokens in logs or query strings after the
  redirect; state/data `0700`; state/job files `0600`; loopback bind only by
  default; browser launch uses `exec` with a fixed command per OS (no shell
  interpolation, no `$BROWSER`).

## Ollama lifecycle and model provisioning

Implemented for fresh data dirs (no `config.yaml`):

- **Reuse existing Ollama.** Probe `OLLAMA_HOST` or `http://127.0.0.1:11434`
  (`/api/tags`). If reachable, reuse it and never stop or modify it.
- **Managed user-level start.** If unreachable, locate `ollama` on `PATH` or
  common install paths. Never auto-install or use `sudo` (the signed installer
  PR owns installing Ollama). Start `ollama serve` detached on a free loopback
  port (`11434`+), `OLLAMA_HOST=127.0.0.1:<port>`, log to
  `<dataDir>/ollama.log`, and record PID/managed in `instance.json`; `stop`
  terminates only the managed process. Missing binary gives an actionable
  error and suggests `--no-models` + a cloud provider.
- **Pinned model set.** Default light tier: `llama3.2:3b` (chat) and
  `nomic-embed-text:v1.5` (embeddings), each with an expected Ollama registry
  digest. Present models are verified against the pin; a mismatch refuses
  with an explanatory error. Missing models are pulled through streaming
  `POST /api/pull` with progress; after pull the digest is re-verified via
  `/api/tags`. Custom `--model` names are verified for presence only.
- **Minimal config bootstrap.** Only when `config.yaml` does not exist:
  write `0600` minimal YAML with `settings.model` /
  `configurations.models.primary = ollama/<model>`,
  `configurations.models.base_url = http://127.0.0.1:<port>`,
  `configurations.embedding = {provider: ollama, model:
  nomic-embed-text:v1.5, base_url: …}`, `agent_mode: auto`,
  `active_channels: [webchat]`, web bind `localhost:3377`. Existing configs
  are never overwritten or modified by `up`.
- **Not yet:** auto-install of Ollama, additional hardware tiers, model
  download disk/RAM preflight, API-key/provider fallback wizard, and model
  update management beyond digest pins.

## `status`, `stop`, `doctor`

- `status`: read `instance.json`; verify health + instance ID; report
  version, PID, port, URL, log path; say "not running" if absent/stale.
- `stop`: send `SIGTERM` to the recorded PID (only if health matches);
  wait for shutdown; clear stale state/lock; never kill an unrelated PID.
- `doctor`: print redacted diagnostics — data-dir perms, config load,
  state/lock health, port availability, WebChat health, Ollama endpoint
  reachability (`GET /api/tags`), and log path; no secrets.

## Security acceptance criteria for later PRs

1. Signed release artifacts + signature-verifying installer before any
   public `curl … | sh` one-liner.
2. Local auth on by default for WebChat/dashboard/setup with the handoff
   flow above; setup token bound to first-run and closed after config.
3. Bind-first port allocation + instance-ID health checks (PR 1).
4. Digest-pinned model pulls, loopback-only user-level Ollama lifecycle.
5. Fresh-VM tests for tampered archives, unauth `/ws`/dashboard rejection,
   Host/DNS-rebinding rejection, port collisions, interrupted pulls,
   upgrade rollback, and multi-user shared-machine assumptions.

## Out of scope for PR 1

Signed installer, Ollama management/model downloads, full auto-config
wizard, service auto-start (systemd/LaunchAgent/Windows), optional Docker
compose bundle, and full test-matrix/docs rewrite (tracked in the v0.9.0
build order).
