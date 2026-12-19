---
title: Docker
description: Run AI Butler in a container — the recommended deployment for most users.
---

Docker is the simplest way to run AI Butler in production. Three compose files ship in the repo for different scenarios.

## Quick Start

```bash
docker run -d \
  --name aibutler \
  -p 3377:3377 \
  -v aibutler-data:/data \
  -e AIBUTLER_ANTHROPIC_API_KEY=sk-ant-... \
  ghcr.io/lumabyteco/aibutler:latest
```

Open `http://localhost:3377` — that's it.

## Docker Compose

The repo ships with three compose files. Pick the one that matches your setup:

### `docker-compose.yml` — Standalone

AI Butler only. Bring your own model (Claude, GPT, Gemini) via API key. Smallest footprint.

```bash
docker compose up -d
```

### `docker-compose.ollama.yml` — Fully Local

AI Butler + Ollama bundled. No API keys, no network calls to external AI providers. Great for privacy-first setups.

```bash
docker compose -f docker-compose.ollama.yml up -d
```

First run pulls a default model (Llama 3.3 or Qwen). Change it with the `OLLAMA_MODEL` env var.

### `docker-compose.full.yml` — Full Smart Home Stack

AI Butler + Ollama + Home Assistant + Mosquitto (MQTT) + Zigbee2MQTT — everything you need for a self-hosted smart home with a voice assistant.

```bash
docker compose -f docker-compose.full.yml up -d
```

## Persistent Data

All state lives in `/data` inside the container:

- `/data/aibutler.db` — SQLite database (memory, sessions, plugins, etc.)
- `/data/plugins/` — installed WASM plugins
- `/data/backups/` — incremental backups
- `/data/vault.json` — encrypted secret vault

Mount a named volume or a host path:

```yaml
services:
  aibutler:
    image: ghcr.io/lumabyteco/aibutler:latest
    volumes:
      - aibutler-data:/data
      # or: - /srv/aibutler:/data

volumes:
  aibutler-data:
```

## Environment Variables

| Variable | Purpose |
|---|---|
| `AIBUTLER_DATA` | Data directory (default `~/.aibutler`; the image sets `/data`) |
| `AIBUTLER_CONFIG` | Explicit config file path (default: `<data-dir>/config.yaml`) |
| `AIBUTLER_ANTHROPIC_API_KEY` | Anthropic API key (env vault fallback) |
| `AIBUTLER_OPENAI_API_KEY` | OpenAI API key (env vault fallback) |
| `AIBUTLER_OPENAI_COMPAT_API_KEY` | Any OpenAI-compatible provider key (env vault fallback) |

Credentials can be set via env vars (the env vault reads any `AIBUTLER_*`
variable as a credential) or stored encrypted with `aibutler vault set`.
For all other settings — web port, model, channels — edit `config.yaml` in
the data directory or mount one at `/data/config.yaml`.

## Image Tags

| Tag | Notes |
|---|---|
| `latest` | Most recent stable release |
| `vX.Y.Z` | Specific version |
| `vX.Y` | Latest patch of a minor version |
| `edge` | Built from `main` branch — pre-release |

Multi-arch images support `linux/amd64`, `linux/arm64`, and `linux/arm/v7` (Raspberry Pi 3+).

## Updating

```bash
docker compose pull
docker compose up -d
```

Data in the named volume persists across image updates. Schema migrations run automatically on startup.

## Backup

```bash
# Hot backup via built-in command
docker exec aibutler aibutler backup create /data/backups/manual.db

# Cold backup
docker compose stop
tar -czf aibutler-backup-$(date +%Y%m%d).tar.gz /var/lib/docker/volumes/aibutler-data
docker compose start
```

## Resource Usage

Typical resource footprint:

| Workload | RAM | CPU |
|---|---|---|
| Idle | ~60 MB | <1% |
| Active chat | ~120 MB | 2–5% |
| With Ollama (7B model) | ~6 GB | 40% during inference |
| With 12 channels active | ~180 MB | 3–8% |
