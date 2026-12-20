# `aibutler up` — One-command bootstrap design

Status: foundation, local model provisioning, default-on local auth, browser
onboarding, the signed `get.aibutler.dev` installer, user-level service
auto-start/self-update, and the optional Docker Compose bundle implemented.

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
aibutler up [--port auto|3377] [--no-open] [--model <name>] [--no-models] [--docker]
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
| `--model <name>` | installed-first, else `qwen3.5:2b-q8_0` | Local chat model to try first on a fresh data dir (custom models are unpinned; the curated fallback catalog is tried next). |
| `--no-models` | off | Skip Ollama detection/provisioning and config bootstrap (use an existing config or cloud provider). |

Environment overrides (read by `aibutler run`/`Bootstrap`, set by `up`):

| Variable | Meaning |
|---|---|
| `AIBUTLER_DATA` | Data directory (existing behaviour; default `~/.aibutler`). |
| `AIBUTLER_AUTO_PORT=1` | Bind-first auto-port mode for the WebChat listener. |
| `AIBUTLER_WEB_PORT=<n>` | Explicit WebChat port override for this run (does not edit config). |
| `AIBUTLER_INSTANCE_ID=<hex>` | Per-process instance identity returned in the `X-Aibutler-Instance` response header. |
| `AIBUTLER_HANDOFF_TOKEN=<hex>` | Per-run browser handoff secret for the local WebChat session cookie. `up` supplies it; `run`/`start` generate one automatically when unset. |
| `AIBUTLER_NO_OLLAMA_DOWNLOAD=1` | Disable automatic Ollama release download on a clean machine (fail with the manual-install hint instead). |
| `AIBUTLER_OLLAMA_URL=<url>` | Ollama endpoint used by the instance (recorded in state for `doctor`/reuse). |
| `AIBUTLER_OLLAMA_PID=<pid>` / `AIBUTLER_OLLAMA_MANAGED=1` | Managed Ollama child started by `up`; `stop` terminates only managed instances. |
| `AIBUTLER_WEB_BIND=<addr>` | Override `configurations.web.bind_address` at runtime (the Docker image sets `0.0.0.0`). |
| `AIBUTLER_LOCAL_AUTH=1` | Force local-session handoff auth even on a non-loopback bind (used by the Docker bundle; the image sets this). |
| `AIBUTLER_LOOPBACK_HOSTS_ONLY=1` | Enforce loopback Host/WebSocket-origin checks even on a non-loopback bind (Docker bundle published only on `127.0.0.1`). |
| `AIBUTLER_VAULT_PASSPHRASE=<secret>` | Use the encrypted file vault instead of the env fallback (Docker bundle persists this in a `0600` host file and injects it via Compose interpolation so onboarding keys survive container restarts). |
| `AIBUTLER_DOCKER_IMAGE=<image>` | Override the image used by `up --docker` (default `ghcr.io/lumabyteco/aibutler:<version>` or `:latest` for dev builds). |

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
| `config.yaml` | Optional user config; created by `up` only when missing on a fresh data dir (auto mode, webchat, local chat/embedding models), never overwritten. |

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
  "ollama_managed": false,
  "docker": false,
  "compose_file": "",
  "compose_project": ""
}
```

Docker instances add `"docker": true`, `compose_file`, and `compose_project`;
`PID` is omitted/0 and `stop` runs `docker compose -p <project> -f <file> down`
instead of signaling a PID.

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

## Service auto-start and self-update

### `aibutler service`

User-level, no-sudo service management (never writes system paths or invokes
sudo):

```
aibutler service install [--no-start]
aibutler service uninstall
aibutler service status
aibutler service start | stop | restart
```

| Platform | Mechanism | File / task |
|---|---|---|
| Linux | `systemd --user` (`systemctl --user daemon-reload/enable/restart`) | `$XDG_CONFIG_HOME/systemd/user/aibutler.service` (or `~/.config/systemd/user/aibutler.service`) |
| macOS | LaunchAgent (`launchctl bootstrap gui/<uid>`) | `~/Library/LaunchAgents/dev.aibutler.agent.plist` |
| Windows | Task Scheduler logon task (`schtasks /SC ONLOGON /RL LIMITED`) | `%LOCALAPPDATA%\aibutler\aibutler-service.cmd` + task `AI Butler` |

The generated unit/plist/task runs `aibutler run` in the foreground under the
user service manager with `AIBUTLER_DATA=<dataDir>` (plus `AIBUTLER_CONFIG`,
`OLLAMA_HOST`, and `AIBUTLER_NO_OLLAMA_DOWNLOAD` when set) and restarts on
failure. `install` enables login auto-start and starts the service now unless
`--no-start` is passed or an instance is already healthy (then it notes the
service takes over at next login / `service restart`). `uninstall` stops and
removes the definition. When the platform service-manager command is absent
(e.g., minimal container/WSL), the unit file is still written and the note is
printed; no sudo fallback is attempted.

### `aibutler update`

```
aibutler update [--check] [--force] [--version vX.Y.Z]
```

Resolves the latest published release (or the requested version), downloads
`checksums.txt` and `checksums.txt.sigstore.json`, verifies the **cosign
keyless signature** pinned to
`https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/<tag>`
with issuer `https://token.actions.githubusercontent.com`, verifies the
platform archive's SHA-256 against the signed checksums, extracts the new
binary to a temp path, verifies it with `version`, then atomically replaces
the current executable (same directory temp + rename, preserving mode). If
post-install verification fails, the previous binary is restored from a
private backup; no `sudo` is used and a non-writable install directory fails
with an actionable error. When `cosign` is absent it downloads pinned cosign
`v3.1.7` and verifies its hard-coded SHA-256 (same table as the installer).
`--check` only reports current vs latest and downloads no release assets.
After a successful update, restart a running instance with
`aibutler stop && aibutler up` or `aibutler service restart`.

## Optional Docker Compose bundle (`up --docker`)

Docker is optional and never required for the default path; native binary
remains the default. `aibutler up --docker` requires `docker` with Compose v2
and otherwise fails with an actionable error (no fallback to sudo).

- Writes a self-contained bundle to `<dataDir>/docker/docker-compose.yml`
  (`0600`; no per-run secrets in the file): one `aibutler` service using
  `ghcr.io/lumabyteco/aibutler:<version>` (or `AIBUTLER_DOCKER_IMAGE`), loopback
  port mapping `127.0.0.1:<port>:3377`, named volume `aibutler-data` mounted at
  `/data`, and `restart: unless-stopped`.
- Compose project name is stable per data directory (`aibutler-<8 hex of
  sha256(abs dataDir)>`) so multiple data dirs do not collide.
- Generates a per-run instance ID + handoff token and (on first use) a random
  vault passphrase stored `0600` at `<dataDir>/docker/vault.passphrase`. The
  values are passed to Compose via environment interpolation
  (`AIBUTLER_INSTANCE_ID`, `AIBUTLER_HANDOFF_TOKEN`,
  `AIBUTLER_VAULT_PASSPHRASE`, `AIBUTLER_PORT`, `AIBUTLER_DOCKER_IMAGE`) and
  never written to the Compose file.
- Container env sets `AIBUTLER_DATA=/data`, `AIBUTLER_WEB_BIND=0.0.0.0`,
  `AIBUTLER_LOCAL_AUTH=1`, and `AIBUTLER_LOOPBACK_HOSTS_ONLY=1` — so the
  server listens for Docker port-forwarding, requires the handoff session
  cookie, and still rejects non-loopback Host headers/WS origins because the
  host port is published only on `127.0.0.1`.
- Waits (up to 90s) for `/healthz` with the matching `X-Aibutler-Instance`
  header, writes the host `instance.json` with Docker metadata, prints/opens
  the handoff URL, and `aibutler stop` runs `docker compose ... down`.
  `docker compose up` failure/timeout prints recent container logs.
- Browser onboarding runs inside the container; the encrypted file vault
  persists API keys in the `/data` volume across restarts. Local Ollama is not
  bundled in this optional path (cloud provider via onboarding, or configure a
  local Ollama endpoint/config separately); model provisioning stays on the
  native `up` path.

The Docker image is built in the release workflow for `linux/amd64` and
`linux/arm64` with the release version baked in, tagged with the version and
`latest`, pushed to `ghcr.io/lumabyteco/aibutler`, and signed with keyless
cosign. Plain `docker run` sets `AIBUTLER_WEB_BIND=0.0.0.0` and
`AIBUTLER_LOCAL_AUTH=1` by default, so the handoff link is printed in
`docker logs` (use the mapped host port).

## Signed release installer (`get.aibutler.dev`)

The public one-line installers live in `website/public/install.sh` and
`website/public/install.ps1`; `website/vercel.json` redirects `/` on host
`get.aibutler.dev` to `/install.sh` (Vercel processes redirects before the
homepage filesystem route). One-time
infrastructure: `get.aibutler.dev` must be added to the `aibutler-website`
Vercel project and its DNS CNAME pointed at Vercel.

```bash
# macOS / Linux
curl -fsSL https://get.aibutler.dev | sh

# Windows (PowerShell 5.1+ / 7+)
irm https://get.aibutler.dev/install.ps1 | iex
```

Both installers:

1. Resolve the latest published GitHub release (or honor
   `AIBUTLER_VERSION=vX.Y.Z`, with or without the leading `v`).
2. Download `checksums.txt` and `checksums.txt.sigstore.json` from the
   release and verify the **cosign keyless signature** with an exact identity
   pin: `https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/<tag>`
   and OIDC issuer `https://token.actions.githubusercontent.com`. A missing
   signature bundle or any verification failure aborts before downloading
   the archive.
3. Download the platform archive (`aibutler_<version>_<os>_<arch>.tar.gz` or
   `.zip`) and require its SHA-256 to match the signed `checksums.txt`.
4. Extract the native binary and install it into a user-local directory —
   **no sudo / no admin rights**: `~/.local/bin/aibutler` (override with
   `AIBUTLER_INSTALL_DIR`; system directories are refused) on macOS/Linux, or
   `%LOCALAPPDATA%\Programs\aibutler\bin\aibutler.exe` on Windows. The
   installed binary is run once with `version` to prove it executes.
5. Run `aibutler up` (the loopback UI/onboarding). `AIBUTLER_NO_UP=1`
   installs only; remaining script args are forwarded to `up` (e.g.
   `curl -fsSL https://get.aibutler.dev | sh -s -- --no-open`).

**Verification dependency and documented downloads.** The installers use an
existing `cosign` on `PATH` (or `AIBUTLER_COSIGN=/path/to/cosign`). If cosign
is missing, they download the pinned cosign `v3.1.7` release asset from
`sigstore/cosign` and verify it against SHA-256 hashes hard-coded in the
installer before executing it. Linux armv7/riscv64 and macOS/Windows amd64
and arm64 have pinned cosign builds; Windows arm64 requires cosign on
`PATH`. The only other downloads are the `LumabyteCo/aibutler` release assets
listed above (and, during `aibutler up`, Ollama/local models from their own
SHA-256-verified installer). `AIBUTLER_RELEASES_BASE_URL` exists for
mirrors/testing and defaults to the GitHub release base over HTTPS.

## Local auth handoff (default-on)

Binding to `127.0.0.1` is not a user boundary on shared machines, and a
hostile web page can reach loopback services unless the browser origin is
controlled. Local-session auth is therefore on by default for every
loopback launch (`aibutler up`, `run`, and `start`).

- On launch the server has a per-run `handoff_token` (256-bit random,
  never logged; stored only in the `0600` state file). `up` generates it and
  passes it via env; plain `run`/`start` generate one in `Bootstrap` when
  `AIBUTLER_HANDOFF_TOKEN` is unset and write it to `instance.json` so
  `aibutler status` shows the same handoff link. Non-loopback binds keep
  their existing auth middleware and do not receive a handoff token.
- The browser opens `http://127.0.0.1:<port>/auth/handoff?code=<token>`.
  The handler checks the code in constant time, sets
  `aibutler_session=<session>; Path=/; HttpOnly; SameSite=Strict; Max-Age=86400`
  and redirects `303` to `/` with `Referrer-Policy: no-referrer` so the code
  is not leaked to external links.
- Browser routes (index, static, `/ws`, `/upload`, `/api/history`, and
  `/api/dashboard/`) require the local-session cookie. `/healthz` remains
  open (only reports health) and carries the instance header;
  `/auth/handoff` is the only unauthenticated entry point.
- Local API routes mounted with their own auth — `/api/setup/`,
  `/api/vscode/`, and `/mcp/v2` — bypass the cookie gate and accept
  **either** the local-session cookie (browser onboarding) **or**
  `Authorization: Bearer <butler_http_token>` (CLI/MCP/VS Code). Both
  paths enforce same-origin and `Content-Type: application/json` on POST;
  an empty bearer token still fails closed with 503 when no session cookie
  is present.
- `Host` headers are validated against the bound address/localhost names
  (`localhost`, `127.0.0.1`, `::1`, or the configured bind address) to
  reject DNS-rebinding requests. The Host guard wraps API routes too.
  Origin checks remain as implemented in `webchat.RequireLocalAuth` /
  WebSocket origin allowlist.
- Security invariants: no tokens in logs or query strings after the
  redirect; state/data `0700`; state/job files `0600`; loopback bind only by
  default; browser launch uses `exec` with a fixed command per OS (no shell
  interpolation, no `$BROWSER`).

## Browser onboarding

The WebChat UI opens a first-run onboarding overlay when
`settings.onboarding_completed` is false (the default for new configs,
including the minimal config written by `up`). It uses the authenticated
local session and the `/api/setup/` API:

| Endpoint | Purpose |
|---|---|
| `GET /api/setup/status` | Completion flag, steps, live model status, and the effective conservative defaults. Model status probes Ollama `GET /api/tags` for local models and checks the vault for cloud keys without exposing secrets. |
| `POST /api/setup/model` | Optional cloud provider key (`anthropic` or `openai`) stored in the vault (`<provider>_api_key`) with the matching model, or `local` model selection, or `skip`. Triggers a live model-adapter reload so chat works without restarting. Never echoes the key. |
| `POST /api/setup/channels` | Optional channel list update (WebChat only by default). |
| `POST /api/setup/complete` | Fills empty settings with conservative defaults (WebChat only, `l1` autonomy, `allowlist` shell mode, preserves user values), persists `settings.onboarding_completed: true` atomically (`0600`), and closes all mutating setup endpoints (`410 Gone`, including after restart). |

The overlay shows model status/progress (with a check-again action and
periodic refresh), an optional cloud-key form with safe defaults summary,
and a single “Start using AI Butler” button. Local-only runs never show a
cost pill and continue to describe local usage as free.

Onboarding is **one-time per config**: the completion flag is persisted, so
subsequent launches go straight to WebChat. Mutations are refused once
complete, and the setup API is never reachable without either the local
session cookie or the local bearer token. The model probe requires no
outbound calls other than the configured local Ollama endpoint.

## Ollama lifecycle and model provisioning

Implemented for fresh data dirs (no `config.yaml`):

- **Reuse existing Ollama.** Probe `OLLAMA_HOST` or `http://127.0.0.1:11434`
  (`/api/tags`). If reachable, reuse it and never stop or modify it.
- **Managed user-level start.** If unreachable, reuse an Ollama binary
  previously installed under `<dataDir>/runtime/ollama/<version>/`, else
  locate `ollama` on `PATH` or common install paths. Start `ollama serve`
  detached on a free loopback port (`11434`+), `OLLAMA_HOST=127.0.0.1:<port>`,
  log to `<dataDir>/ollama.log`, and record PID/managed in `instance.json`;
  `stop` terminates only the managed process.
- **Verified clean-machine auto-install.** If no runtime/binary exists, `up`
  downloads the current official Ollama GitHub release asset for the
  platform (`ollama-darwin.tgz`; Linux `ollama-linux-<arch>.tar.zst`; Windows
  `ollama-windows-<arch>.zip`), verifies its SHA-256 against the release's
  `sha256sum.txt`, and safely extracts it into
  `<dataDir>/runtime/ollama/<version>/` — user-level `0700`, no `sudo`, no
  downloaded install scripts. Archives are checked for path traversal and
  symlink escapes; the Linux `.tar.zst` needs a zstd-capable `tar`. Downloads
  are large (macOS ~195 MB, Windows 466 MB–1.8 GB, Linux ~1.8 GB) and print
  progress. Failures fall back to the warning + launchable-UI path above.
  `AIBUTLER_NO_OLLAMA_DOWNLOAD=1` disables the download.
- **Filtered model catalog (checked 2026-12-20).** Sourced from
  `https://ollama.com/search?c=local&c=tools&s=8` and
  `https://ollama.com/search?c=embedding&c=local`: local only (never cloud),
  tools-capable for chat, download ≤ 4 GB for chat and ≤ 1 GB for embeddings.
  Ordered chat fallbacks: `qwen3.5:2b-q8_0`, `qwen3:4b`, `llama3.2:3b`,
  `lfm3:1.7b-q8_0`, `qwen3:1.7b`, `qwen2.5:3b`. Ordered embedding fallbacks:
  `nomic-embed-text:v1.5`, `embeddinggemma-2:270m-q8_0-text`,
  `mxbai-embed-large:latest`, `all-minilm:l6-v2`. A custom `--model` is
  tried first, then the catalog (deduplicated).
- **Digest pins.** Curated entries carry the full manifest SHA-256 (matching
  the 12-char prefix on `ollama.com/library/<model>/tags`) and are verified
  via `/api/tags` before/after pull; custom models are presence-checked only.
- **Installed-first.** Any already-installed catalog candidate with a
  matching digest is used immediately — no download, works offline.
- **Fallback, not hard failure.** Pull errors (network/unsupported model),
  digest drift, or missing tags are noted and the next candidate is tried.
  If every pinned candidate fails but a candidate exists with a changed
  upstream digest, it is used with an explicit “unpinned fallback” warning.
  As a last resort any installed non-embedding model is used. Embedding
  failure degrades gracefully: chat still works and vector memory waits for
  an embedding model.
- **Always launch.** If no chat model can be prepared at all (e.g., offline
  first run with no models), `up` prints a warning and still starts the
  app/UI without auto-config so the user can configure a provider in the
  browser.
- **Minimal config bootstrap.** Only when `config.yaml` does not exist:
  write `0600` minimal YAML with `settings.model` /
  `configurations.models.primary = ollama/<model>`,
  `configurations.models.base_url = http://127.0.0.1:<port>`, embedding
  config for the selected embedding model (omitted when none), `agent_mode:
  auto`, `active_channels: [webchat]`, web bind `localhost:3377`. Existing
  configs are never overwritten or modified by `up`.
- **Not yet:** additional hardware tiers, model download disk/RAM
  preflight, and model update management beyond digest pins. Cloud-provider
  selection is available in browser onboarding after `up` launches.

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
   public `curl … | sh` one-liner. *(implemented: cosign keyless signature on
   `checksums.txt`, SLSA build provenance attestations, and installers that
   verify both the signature and archive SHA-256)*
2. Local auth on by default for WebChat/dashboard/setup with the handoff
   flow above; setup token bound to first-run and closed after config.
   *(implemented)*
3. Bind-first port allocation + instance-ID health checks (PR 1).
4. Digest-pinned model pulls, loopback-only user-level Ollama lifecycle.
5. Fresh-VM tests for tampered archives, unauth `/ws`/dashboard rejection,
   Host/DNS-rebinding rejection, port collisions, interrupted pulls,
   upgrade rollback, and multi-user shared-machine assumptions.

## Out of scope for this phase

The fresh-VM test matrix and final docs/screenshot retake (tracked in the
v0.9.0 build order).
