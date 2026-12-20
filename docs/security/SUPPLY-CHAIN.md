# Supply Chain Security

**Date:** 2026-12-20
**Scope:** Dependency management, build integrity, vulnerability scanning, release artifacts

## Overview

AI Butler follows supply chain security practices to minimize risk from
third-party dependencies and build infrastructure compromise.

## Dependency Policy

### Minimal Dependencies

The project maintains a minimal dependency footprint:

- **No CGO** — eliminates C library supply chain risk (SQLite is pure Go)
- **Go stdlib preferred** — cryptographic operations use `crypto/ecdsa`,
  `crypto/sha256`, etc., with `golang.org/x/crypto` where the stdlib has gaps
- **Checksums pinned** — module versions are pinned in `go.mod` and verified
  through the checksums in `go.sum`; no vendored source tree is committed
- **Direct dependencies reviewed** — each new dependency requires justification
- **README dependency count** — `scripts/check-doc-counts.sh` enforces that the
  documented direct dependency count matches `go.mod`

### Current Direct Dependencies

| Dependency | Version | Purpose | Risk Level |
|-----------|---------|---------|------------|
| `filippo.io/age` | v1.4.0 | Encryption (vault, remote backups) | Low (well-audited) |
| `github.com/chromedp/chromedp` | v0.24.8 | Browser automation | Medium (drives Chromium) |
| `github.com/extism/go-sdk` | v1.7.1 | WASM plugin runtime | Medium (complex) |
| `github.com/godbus/dbus/v5` | v5.2.4 | Linux D-Bus integration | Low |
| `github.com/ncruces/go-sqlite3` | v0.39.0 | Database (pure Go) | Low (no CGO) |
| `github.com/pelletier/go-toml/v2` | v2.4.3 | TOML config parsing | Low |
| `github.com/zalando/go-keyring` | v0.2.8 | OS keyring access | Low |
| `golang.org/x/crypto` | v0.61.0 | Cryptographic primitives | Low (Go team) |
| `golang.org/x/text` | v0.45.0 | Text encoding and language support | Low (Go team) |
| `gopkg.in/yaml.v3` | v3.0.1 | YAML config parsing | Low |
| `mvdan.cc/sh/v3` | v3.15.0 | Shell parsing | Low |
| `nhooyr.io/websocket` | v1.8.17 | WebSocket support | Low |

Update this table whenever a direct dependency changes.

## Automated Scanning

### GitHub Actions

- **`.github/workflows/security.yml`**
  - **`govulncheck ./...`** on every push and pull request, plus weekly on a
    schedule (Mondays 06:00 UTC) to catch newly disclosed CVEs
  - **Weekly failure alert** — a failed scheduled scan opens or updates a
    tracking issue automatically
  - **Dependency Review** on pull requests (fails on high severity) to flag
    vulnerable dependencies before merge
- **`.github/workflows/ci.yml`**
  - `gofmt` check, `go vet`, docs-count guard, race-enabled test suite,
    cross-platform builds, and website build

### Running Locally

```bash
# Install govulncheck
go install golang.org/x/vuln/cmd/govulncheck@latest

# Scan for vulnerabilities (must report 0)
govulncheck ./...

# Verify dependency checksums
go mod verify

# Check for unused dependencies
go mod tidy -diff
```

## Build Integrity

### Reproducible Builds

- All builds use the Go toolchain pinned in `go.mod`
- `CGO_ENABLED=0` for every release target
- No build-time code generation that varies between environments
- CI builds match local builds

### Binary Verification and Signed Releases

- Release binaries include version information via
  `-ldflags -X github.com/LumabyteCo/aibutler/internal/cli.Version={{.Version}}`
- SHA-256 checksums are published alongside releases (`checksums.txt`),
  covering every archive and SBOM.
- **Cosign keyless signing.** `.github/workflows/release.yml` signs
  `checksums.txt` with `cosign sign-blob` using GitHub Actions OIDC (no
  long-lived signing key) and uploads `checksums.txt.sigstore.json` (Sigstore
  bundle with Fulcio certificate + transparency-log proof) to the draft
  release. The workflow verifies the signature before upload; the expected
  certificate identity is exactly
  `https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/<tag>`
  with OIDC issuer `https://token.actions.githubusercontent.com`. The
  workflow refuses to run from a branch ref so the tag-bound identity holds.
- **SLSA build provenance.** The same workflow generates GitHub artifact
  attestations (`actions/attest-build-provenance` v4) for every archive, SBOM,
  `checksums.txt`, and `checksums.txt.sigstore.json`, retrievable with
  `gh attestation verify <artifact> --repo LumabyteCo/aibutler`.
- Release archives are built by `.github/workflows/release.yml` (GoReleaser
  v2) on `v*` tags; `workflow_dispatch` can re-run an existing tag from that
  tag ref (`gh workflow run release.yml --ref vX.Y.Z -f tag=vX.Y.Z`).
- Releases are created as **drafts** for asset/SBOM/signature/attestation
  review before publishing.
- **Container image.** The release workflow also builds multi-arch
  (`linux/amd64`, `linux/arm64`) `ghcr.io/lumabyteco/aibutler` images with the
  release version baked in, pushes version/tag/`latest`, and signs the image
  digest with keyless cosign (verify with `cosign verify
  ghcr.io/lumabyteco/aibutler:<version>` against the tag workflow identity).
- **One-line installer.** `https://get.aibutler.dev` serves
  `website/public/install.sh` (and `/install.ps1` for Windows) through a Vercel
  host-specific root redirect to `/install.sh`. The installers verify the cosign signature on
  `checksums.txt`, then verify the downloaded archive's SHA-256 against the
  signed checksums, extract the native binary into a user-local directory
  (no sudo/admin), and run `aibutler up`. If `cosign` is not on `PATH`, the
  installer downloads a pinned cosign `v3.1.7` asset and verifies it against
  SHA-256 hashes hard-coded in the script before execution. The installer
  fails closed on unsigned releases or any signature/checksum mismatch.

#### Verifying a release manually

```bash
# Verify the signed checksums file (identity is bound to the release tag).
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/v0.9.0" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  checksums.txt

# Verify the archive checksum.
sha256sum -c checksums.txt --ignore-missing

# Verify the SLSA build provenance attestation.
gh attestation verify aibutler_0.9.0_linux_amd64.tar.gz --repo LumabyteCo/aibutler
```

## Incident Response

If a dependency vulnerability is discovered:

1. Check if the vulnerable code path is reachable (`govulncheck`)
2. If reachable, update the dependency immediately
3. If not reachable, schedule the update for the next release
4. Document the vulnerability and resolution in CHANGELOG

## SBOM

Each release archive ships with a CycloneDX JSON SBOM
(`aibutler_<version>_<os>_<arch>_sbom.cdx.json`) generated by syft during the
release workflow, alongside SHA-256 checksums.

For a quick local inventory of a built binary:

```bash
go version -m ./aibutler
```

This lists all compiled-in dependencies with their exact versions.

## Remaining hardening

- **Reproducible-build attestations** for release artifacts
- **Homebrew formula** with signed bottles/release verification
