# Docker Deployment

Docker is optional; native `aibutler up` needs no Docker.

## One-command compose bundle

```bash
aibutler up --docker
aibutler status
aibutler stop
```

Requires Docker with Compose v2. `up --docker` writes
`<dataDir>/docker/docker-compose.yml`, publishes only
`127.0.0.1:<port>:3377`, passes a per-run handoff token + persisted vault
passphrase via environment interpolation (not in the file), waits for
instance-verified `/healthz`, and prints the handoff URL. Browser onboarding
runs inside the container; the encrypted file vault persists keys in the
`/data` volume.

## Plain Docker

```bash
docker run -d --name aibutler \
  -p 127.0.0.1:3377:3377 \
  -v aibutler-data:/data \
  ghcr.io/lumabyteco/aibutler:latest
docker logs aibutler   # open the WebChat handoff link printed in the logs
```

The image defaults to `AIBUTLER_WEB_BIND=0.0.0.0` and
`AIBUTLER_LOCAL_AUTH=1`, so use the handoff link; add
`AIBUTLER_VAULT_PASSPHRASE` for persistent encrypted vault storage, or use the
env vault (`AIBUTLER_ANTHROPIC_API_KEY`, `AIBUTLER_OPENAI_API_KEY`).

## Compose files (source checkout)

```bash
docker compose up -d                               # AI Butler standalone (local build)
docker compose -f docker-compose.ollama.yml up -d  # + Ollama service
docker compose -f docker-compose.full.yml up -d    # + Ollama + Home Assistant
```

## Build Only

```bash
docker build --build-arg VERSION=dev -t aibutler .
docker run -d -p 127.0.0.1:3377:3377 -v aibutler-data:/data aibutler
```

## Health Check

`/healthz` is open (no handoff cookie) and reports DB health:

```bash
curl http://localhost:3377/healthz
```

## Data Persistence

Everything lives under `/data` (`aibutler.db`, `config.yaml`, `vault/`,
`backups/`). Mount a named volume or host path at `/data`.

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `AIBUTLER_DATA` | Data directory path | `/data` |
| `AIBUTLER_WEB_BIND` | Listen address | `0.0.0.0` |
| `AIBUTLER_LOCAL_AUTH` | Require handoff-session auth | `1` |
| `AIBUTLER_LOOPBACK_HOSTS_ONLY` | Enforce loopback Host/origin checks | unset (set by `up --docker`) |
| `AIBUTLER_VAULT_PASSPHRASE` | Use encrypted file vault with this passphrase | unset (env vault fallback) |
| `AIBUTLER_INSTANCE_ID` / `AIBUTLER_HANDOFF_TOKEN` | Instance identity/handoff | generated |

## Published image

Release tags publish `ghcr.io/lumabyteco/aibutler:<version>`, `:v<version>`, and
`:latest` for `linux/amd64` and `linux/arm64`; the image digest is signed with
keyless cosign.
