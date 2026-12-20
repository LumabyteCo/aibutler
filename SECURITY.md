# Security Policy

AI Butler takes security seriously. This document explains how to report a vulnerability, our current audit posture, and the security architecture you can rely on.

## Supported Versions

| Version | Supported |
|---------|-----------|
| v0.9.x  | ✅ |
| Older development builds (v0.1–v0.8) | ❌ |

## Reporting a Vulnerability

**Please do not open a public GitHub issue for security-sensitive reports.**

Instead, email `security@lumabyte.co` with:

1. **Description** of the vulnerability
2. **Steps to reproduce** (or a working proof-of-concept)
3. **Impact** — who is affected and what they can exploit
4. **Suggested fix** (if any)
5. **Your name / handle** (so we can credit you in the advisory, unless you prefer to remain anonymous)

### Response timeline

| Severity | Acknowledgement | Initial triage | Fix target |
|---|---|---|---|
| **Critical** (RCE, auth bypass, data exfiltration) | Within 24h | Within 48h | Within 7 days |
| **High** (privilege escalation, injection) | Within 48h | Within 5 days | Within 14 days |
| **Medium** (XSS, CSRF, info disclosure) | Within 5 days | Within 10 days | Next release |
| **Low** (hardening, defense-in-depth) | Within 10 days | — | Best effort |

We coordinate disclosure timelines with reporters. Credit in the release notes is standard unless you request otherwise.

### Safe harbor

We will not pursue legal action against researchers who:

- Act in good faith and avoid privacy violations, data destruction, or service disruption
- Give us reasonable time to fix the issue before public disclosure
- Do not attempt to exploit the vulnerability beyond what is necessary to demonstrate it
- Do not access or modify data belonging to other users

## Security Architecture

AI Butler is built with a **security-first** architecture. Every tool call is gated, every external call is audited, and untrusted input is validated and bounded.

### Capability engine

Every tool (`file.edit`, `shell.exec`, `iot.safety.control`, etc.) requires a granted capability at call time. Capabilities flow through context and cannot be forged. Plugin tool calls are routed through the same capability dispatcher: the host forwards the plugin's manifest capabilities, and the dispatcher re-checks each tool's capability, hooks, and confirmation rules. The capability engine logs grants, denials, and tool invocations to the audit trail stored in SQLite.

### Role-based access control (RBAC)

Four built-in roles with different permission sets: `admin`, `user`, `viewer`, `agent`. Admins can create/manage users; regular users can execute tools; viewers get read-only access; agents (used for A2A peers) can only execute tools they've been explicitly granted.

### Authentication (beta)

- **Password** — bcrypt with per-user salt
- **TOTP 2FA** — RFC 6238, compatible with any standard authenticator
- **OIDC SSO** — Auth0, Okta, Keycloak, Authelia, ZITADEL, Google Workspace
- **FIDO2 / WebAuthn** — hardware security keys (YubiKey, SoloKey, Apple Touch ID, etc.)

All auth methods are implemented and pass unit tests. Real-world validation in production deployments is the `beta` classification reason.

### Local HTTP API and WebSocket protection

- Local loopback launches require a per-run handoff link (`/auth/handoff?code=…`) exchanged for an `HttpOnly; SameSite=Strict` session cookie. WebChat, `/ws`, `/upload`, `/api/history`, and `/api/dashboard/` reject unauthenticated requests, and `Host` headers are validated against loopback names to block DNS rebinding.
- `/mcp/v2`, `/api/vscode/`, and the browser onboarding wizard (`/api/setup/`) accept either that session cookie or `Authorization: Bearer <token>` (`butler_http_token`, generated on first run and stored in the vault via `aibutler vault get butler_http_token`). Both paths require `Content-Type: application/json` on POST and reject cross-origin browser requests. Setup mutations return `410 Gone` after onboarding completes (persisted in `settings.onboarding_completed`).
- Loopback WebSocket connections enforce an origin allowlist; same-host browser pages and non-browser clients without an `Origin` header are unaffected.
- The A2A HTTP server binds to `127.0.0.1` by default and applies per-IP rate limiting (100 requests/minute). Webchat authentication applies its own per-address rate limit.

### Sandboxing

- **Shell commands** — allowlisted by first command with argument guards on an in-process POSIX interpreter. Shell metacharacters are rejected, `find -exec`/`-execdir`/`-ok`/`-okdir`/`-delete` and redirections are refused, and `env` is excluded from the default allowlist because it could delegate execution past the first-command check. The `unshare`/`sandbox-exec` wrappers exist in the tree but are **not** wired into `shell.exec`, so this is **not an OS sandbox**: treat any shell grant as user-level access and prefer read-only defaults.
- **AppleScript / JXA** — AppleScript calls are limited by a first-command and `tell`-target allowlist. JavaScript for Automation (JXA) is disabled by default and requires `configurations.security.applescript.allow_jxa: true` because the AppleScript allowlist cannot confine JXA.
- **PowerShell** — quote-aware chaining guard; parenthesized nested commands are rejected while quoted paths containing parentheses remain allowed.
- **File operations** — workspace boundary enforced on every path; symlink traversal blocked; absolute paths outside the workspace refused.
- **WASM plugins** — run in an Extism sandbox with zero filesystem, network, or syscall access by default. Every capability must be declared in the plugin manifest and granted by the user; the plugin manifest is scanned and periodically rescanned for risky imports.
- **Subprocess bridges** — inherit the same shell policy as `shell.exec`.

### Network defense

- **SSRF protection** — HTTP proxy and browser tools block requests to private IP ranges (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `127.0.0.0/8`, `169.254.0.0/16`, `fc00::/7`, and link-local IPv6)
- **Home Assistant transport policy** — the adapter sends a long-lived bearer token, so `ha_url` is validated at startup: HTTPS is accepted; HTTP to loopback is accepted; HTTP to LAN/private addresses is accepted with a warning; HTTP to any other host is refused unless `configurations.iot.ha_allow_insecure_http: true` is set deliberately. Service parameters cannot retarget a command to an entity other than the one the capability/tier/PIN check approved.
- **A2A peer transport policy** — delegation to an HTTPS peer is always accepted; plain HTTP to loopback/LAN peers is allowed with a warning when a token is involved; plain HTTP to any other host is refused when a bearer token would be sent.
- **Webhook signature verification** — the custom webhook channel verifies HMAC-SHA256 (or a bearer token) when configured; provider verifiers are implemented for Telegram secret tokens (`X-Telegram-Bot-Api-Secret-Token`), Slack HMAC-SHA256, and Discord Ed25519
- **TLS** — webchat binds to localhost by default. The low-level `StartInternet` adapter supports TLS with operator-provided certificate and key files; automatic ACME/`autocert`, password, and TOTP internet mode remain roadmap work. LAN discovery is UDP broadcast discovery only — it does not provision certificates or PIN pairing. Use a hardened TLS reverse proxy for internet-facing deployments.

### Secrets management

- **Vault** — credentials stored in the OS keyring (macOS Keychain, GNOME Keyring, Windows Credential Manager), with an age-encrypted file fallback when no keyring is available, and an environment-variable fallback for containers/CI.
- **MCP servers** — use `vault_env`, `vault_headers`, or `bearer_token_key` for secrets; plain `env`/`headers` are for non-secret configuration.
- **No default credentials** — first-run setup always requires explicit configuration.

### Data at rest

- The data directory (`~/.aibutler` by default) is created with `0700` permissions. The SQLite database inside it is protected by the directory and OS account permissions; the application does not force the database file itself to `0600`.
- Local backup snapshots can be encrypted with NaCl secretbox (backup files written `0600`).
- Remote backup destinations (S3-compatible or HTTP PUT) are encrypted **client-side** with age (scrypt passphrase) before upload; server-side encryption is a deployment/storage configuration outside the application.

### Input validation

- Inbound channel webhook handlers cap request bodies at 1 MiB.
- Local JSON APIs (MCP v2, A2A, dashboard mutations, editor endpoints) use bounded strict JSON decoding (`internal/jsonio`): 1 MiB request cap, rejection of trailing data, and HTTP 413 on oversized bodies. Upstream model/embedding responses are capped at 16 MiB.
- File paths are validated against workspace boundaries before any I/O.
- Tool schemas are enforced via JSON schema validation before execution.
- Markdown rendering uses a safe HTML allow-list to prevent XSS.

## Audit Posture

### Current (v0.9)

- **v0.9 hardening** — default-on loopback handoff session auth + Host guard; browser onboarding with vault-backed optional cloud key and live adapter reload; keyless cosign signatures + SLSA build provenance attestations on releases; signature-verifying user-local installers; user-level service auto-start + verified self-update with rollback; optional Docker Compose bundle with loopback-only port, handoff auth, Host guard, and encrypted file-vault persistence.

- **59 internal security review passes** across the v0.1–v0.7 development cycles (plus the v0.8 hardening changes below). 74 findings were discovered across these passes; 70+ have been fixed. The remaining items are tracked internally and will be resolved before v1.0.
- **v0.8 hardening** — local HTTP API bearer authentication and origin checks; plugin tool calls routed through the capability dispatcher; Home Assistant entity-authorization invariant and 4 MiB response cap; shell argument guards and JXA default-deny; Home Assistant and A2A URL transport policies; bounded strict JSON decoding across local APIs and model clients; voice STT path-traversal, embedding-index, and Discord heartbeat fixes.
- **`govulncheck` clean** — zero known CVEs in dependencies. CI runs `govulncheck` on every push and pull request, and weekly on a schedule; a failed weekly scan opens a tracking issue automatically.
- **`go vet ./...` clean** — zero vet warnings.
- **gosec v2** — 215 findings: 30 high-severity, all triaged as validated paths or benign conversions (evidence snapshot 2026-12-19). Full triage and the auditor hand-off live in [docs/security/AUDIT-READINESS.md](docs/security/AUDIT-READINESS.md).
- **Integration tests** cover the full agent loop, capability enforcement, channel adapters, and auth flows.
- **Release artifacts** carry per-archive CycloneDX SBOMs, SHA-256 checksums, a keyless **cosign** signature bundle (`checksums.txt.sigstore.json`), and **SLSA build provenance** attestations via the tag-driven draft release workflow. The `get.aibutler.dev` installers verify the cosign signature (tag-bound workflow identity) and archive SHA-256 before installing a user-local binary and running `aibutler up` — no sudo/admin.

### Planned (before v1.0)

- **External third-party security audit** — readiness package and gosec triage are published in [docs/security/AUDIT-READINESS.md](docs/security/AUDIT-READINESS.md); the independent report will be published when complete
- **Bug bounty program** — scope, rewards, and rules published alongside the audit
- **Reproducible-build attestations** for release artifacts
- **Homebrew formula** with verified releases

**Important:** The 59 review passes are all internal. They are deep and thorough, but they are not a substitute for an external review. If you're deploying AI Butler in a production environment with sensitive data, please treat it as beta software until the external audit is complete.

## Threat Model

AI Butler is designed for these primary threats:

1. **Malicious tool inputs** — model-generated inputs are untrusted; every tool validates schemas and sanitizes outputs
2. **Compromised MCP servers or A2A peers** — external services can only access capabilities explicitly granted; all responses are validated and bounded
3. **Hostile web content** — browser tools apply SSRF protection and workspace/sandbox limits
4. **Plugin supply chain attacks** — plugins are scanned for risky imports; the Extism sandbox limits access to declared capabilities
5. **Credential theft** — secrets live in the OS keyring or an encrypted vault file; never logged, never serialized to disk in plaintext
6. **Multi-tenant privilege escalation** — RBAC enforced at the tool-call level; no shared session state

### Out of scope (for now)

- **Physical access** to the host machine
- **Kernel or hypervisor compromise**
- **Model weights exfiltration** (use local models if this is a concern)
- **Side-channel attacks** (timing, cache, speculative execution)
- **Nation-state-level adversaries**

## Security Disclosures

Past advisories will be listed here. The repo is new; no advisories yet.

## References

- [`docs/security/SECURITY-MODEL.md`](docs/security/SECURITY-MODEL.md) — capability engine, vault, and shell model
- [`docs/security/AUDIT-READINESS.md`](docs/security/AUDIT-READINESS.md) — external audit hand-off package and gosec triage
- [`docs/security/SUPPLY-CHAIN.md`](docs/security/SUPPLY-CHAIN.md) — dependency policy, scanning, and SBOMs
- [Security overview on docs.aibutler.dev](https://docs.aibutler.dev/security/model/)
