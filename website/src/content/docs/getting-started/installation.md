---
title: Installation
description: How to install AI Butler on any platform.
---

## Requirements

- **Go 1.26.2+** (for building from source)
- **No CGO required** — pure Go, zero C dependencies
- **No external services required** — SQLite embedded, no Redis/Postgres/Docker needed

## From Source

```bash
git clone https://github.com/LumabyteCo/aibutler.git
cd aibutler
CGO_ENABLED=0 go build -o aibutler .
sudo mv aibutler /usr/local/bin/
```

## One-line installer (recommended)

```bash
# macOS / Linux
curl -fsSL https://get.aibutler.dev | sh

# Windows (PowerShell 5.1+ or 7+)
irm https://get.aibutler.dev/install.ps1 | iex
```

The installer is **signature-verified and user-local** — no sudo or admin
rights:

1. Resolves the latest published release (or honors
   `AIBUTLER_VERSION=vX.Y.Z`).
2. Downloads `checksums.txt` and `checksums.txt.sigstore.json` and verifies
   the **cosign keyless signature** bound to the exact release tag
   (`https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/<tag>`,
   issuer `https://token.actions.githubusercontent.com`). Unsigned releases
   or a bad signature abort immediately.
3. Downloads the archive for your platform, verifies its SHA-256 against the
   signed checksums, extracts `aibutler`, installs it to `~/.local/bin/aibutler`
   (Windows: `%LOCALAPPDATA%\Programs\aibutler\bin\aibutler.exe`), verifies
   it runs, and executes `aibutler up` to start the loopback UI and onboarding.

If `cosign` is not installed, the installer downloads the pinned cosign
`v3.1.7` release asset and verifies its hard-coded SHA-256 before use. Only
documented downloads are made: AI Butler GitHub release assets, pinned cosign
(if needed), and the SHA-256-verified Ollama/model downloads that `aibutler up`
performs on first run. Set `AIBUTLER_NO_UP=1` to install without starting
`aibutler up`, or `AIBUTLER_INSTALL_DIR=/some/user/dir` to choose the install
directory. On Windows ARM64, install `cosign` on `PATH` first (no pinned
cosign Windows ARM64 build is published).

## Auto-start at login and updates

```bash
# Run at login as a user-level service (no sudo / admin):
# systemd --user on Linux, LaunchAgent on macOS, logon Scheduled Task on Windows
aibutler service install            # add --no-start to enable without starting now
aibutler service status
aibutler service restart
aibutler service uninstall

# Check for / verify and install the latest signed release
aibutler update --check
aibutler update
```

`aibutler update` verifies the cosign signature on `checksums.txt` and the
archive SHA-256, verifies the new binary with `version`, replaces the current
executable atomically, and restores the previous binary if verification
fails. Restart a running instance afterward (`aibutler stop && aibutler up`
or `aibutler service restart`).

## Verify a release manually

```bash
# Download checksums.txt and checksums.txt.sigstore.json from the release, then:
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/v0.9.0" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  checksums.txt

# Inspect the SLSA build provenance attestation for an archive
gh attestation verify aibutler_0.9.0_linux_amd64.tar.gz --repo LumabyteCo/aibutler
```

Release archives are named `aibutler_<version>_<os>_<arch>.tar.gz` (`.zip`
for Windows) and ship with one CycloneDX SBOM (`*_sbom.cdx.json`) each.

## Docker (optional)

```bash
# One-command compose bundle (loopback port, persistent volume, handoff auth):
aibutler up --docker
aibutler status
aibutler stop

# Or plain Docker (handoff link is printed in the container logs):
docker run -d --name aibutler \
  -p 127.0.0.1:3377:3377 \
  -v aibutler-data:/data \
  ghcr.io/lumabyteco/aibutler:latest
docker logs aibutler
```

Or with Docker Compose from a source checkout:

```bash
docker compose up -d                               # AI Butler standalone (local build)
docker compose -f docker-compose.ollama.yml up -d  # + Ollama service
docker compose -f docker-compose.full.yml up -d    # + Ollama + Home Assistant
```

See [Docker deployment](/deploy/docker/) for environment variables, image
signing, and updates.

## Kubernetes

```bash
helm install aibutler deploy/helm/aibutler/
```

## systemd Service

```bash
sudo deploy/systemd/install.sh
```

## Verify Installation

```bash
aibutler version
aibutler integrity  # Check database health
```

## Cross-Compilation

AI Butler builds for any platform Go supports:

```bash
# Linux ARM (Raspberry Pi)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o aibutler .

# Linux RISC-V
CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build -o aibutler .

# Windows
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o aibutler.exe .
```
