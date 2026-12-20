# WebChat

Built-in web interface. No third-party setup. Start AI Butler and open the browser handoff link.

## What You Get

- Browser-based chat at the per-run handoff link
  (`http://127.0.0.1:<port>/auth/handoff?code=…`)
- Real-time streaming via WebSocket
- File upload (up to 20 MB)
- Dark mode
- Locale: English and Arabic (RTL)
- Typing indicators
- First-run onboarding overlay (model status, optional vault-backed cloud key, safe defaults)

## Quick Start

```bash
aibutler up         # local model provisioning + handoff link + browser onboarding
# or: aibutler status   (reprint the handoff link for a running instance)
```

Loopback WebChat requires the per-run handoff session cookie by default;
opening `http://localhost:3377` without it returns `401`.

## Configuration

In `~/.aibutler/config.yaml`:

```yaml
settings:
  active_channels:
    - webchat

configurations:
  web:
    port: 3377
    bind_address: localhost
    max_upload_size_mb: 20
```

### Config Fields

| Field | Default | Description |
|-------|---------|-------------|
| `port` | 3377 | HTTP server port |
| `bind_address` | localhost | Interface to bind to |
| `max_upload_size_mb` | 20 | Max file upload size in MB |

## Access from Other Devices on LAN

By default, WebChat only listens on `localhost` (not reachable from other machines). To open it to your local network:

```yaml
configurations:
  web:
    bind_address: "0.0.0.0"
```

Then access it from any device at `http://<your-ip>:3377`.

**Security note:** `localhost` binding is intentional, and loopback launches
use default-on handoff-session auth plus a loopback Host guard. Changing to
`0.0.0.0` exposes the listener to your network; use a reverse proxy with
authentication (or the beta password/TOTP/RBAC/OIDC/WebAuthn surfaces) and do
not rely on the local handoff cookie for remote clients. The local API
(`/mcp/v2`, `/api/vscode/`, `/api/setup/`) accepts a vault-backed bearer
token (`butler_http_token`). See [Security Model](../security/SECURITY-MODEL.md).

## How It Works

WebChat serves a static HTML/JS frontend and opens a WebSocket connection at `/ws`. Messages flow as JSON frames:

```json
{"type": "message", "text": "hello"}
{"type": "typing"}
{"type": "file", "file_id": "upload-..."}
```

File uploads go to `POST /upload` as multipart form data and return a `file_id` reference.

## Channel Config (Optional)

```yaml
configurations:
  channels:
    webchat:
      enabled: true
      typing_indicators: true
```
