# Release Guide

This is the maintainer checklist for publishing an AI Butler release. Every
release is a **truth pass**: what the repository, README, SECURITY.md,
CHANGELOG, website, and release artifacts say must match what the code
actually does.

## Versioning

AI Butler follows [Semantic Versioning](https://semver.org/):

- **Major** (`X.0.0`) — incompatible changes, or the v1.0 milestone.
- **Minor** (`0.X.0`) — new user-visible capabilities (even before v1.0).
- **Patch** (`0.X.Y`) — fixes only.

The version reported by `aibutler version` is
`internal/cli/app.go` → `var Version`. GoReleaser, Docker, and local builds
can override it at build time with `-ldflags -X ...internal/cli.Version={{.Version}}`
(the source value is bumped in the release PR for source builds).

Published tags are immutable. Never move or reuse a published tag; cut a new
patch release instead.

## 1. Pre-flight: scope and polish

1. **Triage open pull requests.** Merge ready security and dependency PRs
   before the release, or explicitly defer them with a note in the release
   checklist. Do not cut a release while a security PR has unresolved
   conflicts.
2. **Sync `main`.** `git fetch public && git checkout main && git pull --ff-only public main`.
   Confirm CI, Security, and Website build are green on `main`.
3. **Check the website source of truth.** The site lives in `website/` in this
   repository; Vercel deploys `main` with Root Directory `website`. Any
   website change that matters for the release must be committed here first.
4. **Run the documentation truth pass** (see next section).
5. **Update the version and release notes** (see section 3).
6. **Run the verification gates** (see section 4) and open a release PR.
   Merge it only after GitHub checks are green.

## 2. Documentation truth pass

Every capability, count, security property, and platform claim in the docs
must be backed by code or by the release artifacts. Specifically:

- **README.md** — feature status (`ready` / `beta` / roadmap), version
  banner and badges, Key Numbers, channel/provider counts, roadmap targets.
- **SECURITY.md** — supported versions, security architecture, audit
  posture, and current gaps.
- **docs/security/** — `SECURITY-MODEL.md`, `SUPPLY-CHAIN.md`, and
  `AUDIT-READINESS.md` (evidence snapshot date, test/package counts,
  dependency table).
- **website/src/content/docs/** — user-facing docs must agree with the
  repository docs and code.

Rules that came out of the v0.8.0 release review:

- **Verify security claims against the implementation.** Do not claim
  OS-level sandboxing for an in-process interpreter, self-signed LAN
  certificates or PIN pairing that do not exist, `autocert` when internet
  mode requires operator-provided cert/key files, `0600` database permissions
  that the code does not set, or server-side encryption when backups are
  encrypted client-side (age/NaCl).
- **Run `bash scripts/check-doc-counts.sh`.** It compares README counts with
  the tracked tree (tests, SQLite tables, migrations, direct dependencies)
  and warns on package drift. Compute counts from the tracked repository
  (ignore untracked local directories such as `scratch/`); the Linux CI job
  is authoritative. Fix the README rather than the guard.
- **Move time-sensitive docs forward.** When cutting a minor release, remove
  stale "New in vX" banners for older releases, update roadmap target
  versions, and bump the SECURITY supported-version table.
- **Record client actions and breaking changes** in the release notes.
  Examples: bearer-token requirements for local HTTP APIs, new config
  fields, renamed pages/URLs with redirects.

## 3. Version, banner, and changelog

1. In `CHANGELOG.md`, move the `[Unreleased]` entries into a versioned
   section:

   ```markdown
   ## [0.8.0] — 2026-12-19 — Short release title

   ### Added
   ...
   ### Changed
   ...
   ### Fixed
   ...
   ### Security
   ...
   ```

   Leave a fresh `## [Unreleased]` stub above it for work after the release.
   Include user-visible capabilities, client actions, security fixes, and
   significant dependency bumps.
2. Bump `Version` in `internal/cli/app.go`.
3. Update `README.md`: version badge, release banner, "New in" highlights,
   and any shifted roadmap targets.
4. Update `SECURITY.md` supported versions (for example `v0.8.x ✅`, older
   development builds ❌).
5. Check `docs/eval/BASELINE.md` or other dated evidence snapshots if they
   reference the previous version.

## 4. Verification gates

Run these before merging the release PR, and let the full GitHub CI matrix
(including Website build, Integration & Security, lint, and the security
workflow) confirm them on the PR:

```bash
# Formatting and static checks (matches the CI lint job)
gofmt -l $(git ls-files '*.go')
go vet ./...
go mod verify
go mod tidy -diff

# Full race-enabled test suite
go test ./... -race -count=1 -timeout=15m

# Dependency vulnerabilities (must report 0)
~/go/bin/govulncheck ./...

# README counts guard
bash scripts/check-doc-counts.sh

# Website build (Astro + Starlight)
cd website && npm ci && npm run build
```

Optional but recommended when touching security-sensitive code:
`gosec -fmt=json -out=gosec.json ./...` and update the triage notes in
`docs/security/AUDIT-READINESS.md`.

## 5. Tag and draft release

1. After the release PR is merged and `main` is green, tag the merge commit:

   ```bash
   git checkout main && git pull --ff-only public main
   git tag -a v0.8.0 -m "v0.8.0"
   git push public v0.8.0
   ```

2. Pushing a `v*` tag runs `.github/workflows/release.yml` → GoReleaser v2,
   which builds the cross-platform archives, one CycloneDX SBOM per archive,
   and `checksums.txt`, then creates a **draft** GitHub release. The same
   workflow signs `checksums.txt` with **cosign keyless** (Sigstore bundle
   `checksums.txt.sigstore.json`, certificate bound to
   `https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/<tag>`)
   and generates **SLSA build provenance attestations** for the archives,
   SBOMs, checksums, and signature bundle via GitHub's attestations API.
   `workflow_dispatch` can re-run an existing tag, but it must be dispatched
   **from that tag ref** so the certificate identity is tag-bound:

   ```bash
   gh workflow run release.yml --ref v0.9.0 -f tag=v0.9.0
   ```

   The workflow's first step rejects branch refs for this reason.
3. **Review the draft before publishing:**
   - every expected platform archive is present (Linux, macOS, Windows;
     amd64/arm64 plus the supported armv7/riscv64 targets);
   - `checksums.txt` and `checksums.txt.sigstore.json` are present;
   - verify the cosign signature against the tag identity:

     ```bash
     cosign verify-blob \
       --bundle checksums.txt.sigstore.json \
       --certificate-identity "https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/v0.9.0" \
       --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
       checksums.txt
     ```

   - verify build provenance for a downloaded archive:
     `gh attestation verify aibutler_0.9.0_linux_amd64.tar.gz --repo LumabyteCo/aibutler`
     (or pass the downloaded file path);
   - confirm the **Build & sign Docker image** job pushed
     `ghcr.io/lumabyteco/aibutler:0.9.0`, `:v0.9.0`, and `:latest` for
     `linux/amd64`/`linux/arm64` and signed the digest with keyless cosign
     (`cosign verify ghcr.io/lumabyteco/aibutler:0.9.0 --certificate-identity
     "https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/v0.9.0"
     --certificate-oidc-issuer https://token.actions.githubusercontent.com`);
   - there is exactly one `*_sbom.cdx.json` per archive, valid JSON with `bomFormat: CycloneDX` and the generator's actual `specVersion` (do not hard-code a spec version in docs without checking the artifact);
   - the release notes link to `CHANGELOG.md` and accurately describe the
     changes;
   - smoke-test a downloaded binary: `./aibutler version` reports the new
     version.
4. Publish explicitly after review:

   ```bash
   gh release edit v0.8.0 --draft=false
   ```

## 6. Post-release verification

- Confirm the GitHub release is public and the tag points at the intended
  commit.
- Confirm Vercel's **Production** deployment for the new `main` commit is
  Ready and that `https://www.aibutler.dev`, `https://docs.aibutler.dev`, and
  the signed installer endpoints serve it:
  `curl -fsSL https://get.aibutler.dev | head -1` should be the shell script
  (not the website HTML), and `https://get.aibutler.dev/install.ps1` should
  return the PowerShell installer. `get.aibutler.dev` must be attached to
  the `aibutler-website` Vercel project with a DNS CNAME pointed at Vercel;
  `website/vercel.json` handles the host-specific root redirect to `/install.sh`.
- Smoke-test the installer in a clean temp home with
  `AIBUTLER_VERSION=v0.9.0 AIBUTLER_NO_UP=1 AIBUTLER_INSTALL_DIR="$TMP/bin"`
  (and `curl -fsSL https://get.aibutler.dev | sh`) and confirm the installed
  binary reports the new version.
- Compare the live site with a clean local build of `website/` from the
  tagged commit (same route set, page text, titles, and descriptions; only
  deployment-injected analytics may differ).
- Close the release milestone, update the roadmap/announcements, and clean
  up merged branches and temporary worktrees.

## Release lessons learned

These are specific failure modes from past releases. Check them every time.

- **Uncommitted local work is never deployed.** The public repository
  (`website/`) is the source of truth. Changes sitting uncommitted in another
  checkout are invisible to Vercel; commit and merge them before expecting
  them live.
- **A Vercel repository or Root Directory change does not deploy a previous
  commit by itself.** Trigger a fresh deployment after changing project
  settings. A deployment created seconds before the setting update can still
  build from the old root and fail with `astro: command not found`.
- **Verify the production alias, not a preview.** Preview deployments are
  protected by Vercel Authentication and can be misleading. Check
  `www.aibutler.dev` and `docs.aibutler.dev` directly, and compare against a
  local build of the merged commit.
- **Account for trailing-slash normalization.** With `trailingSlash: true`,
  Vercel normalizes `/path` to `/path/` before applying redirects. Add
  redirects for both forms and test both live (for example,
  `/config/three-enriches` and `/config/three-enriches/`).
- **Resolve security PRs before tagging.** Integrate pending security
  hardening, refresh their README counts after rebasing, and rerun CI rather
  than releasing around them.
- **Refresh counts from tracked files.** Local untracked packages inflated
  the README package count; the Linux CI warning exposed the drift. Update
  the README to the guard's expected values.
- **Draft releases are intentionally private.** Do not announce or publish
  until archives, checksums, SBOMs, signature bundle, attestations, and notes
  have been reviewed.
- **Signatures are tag-bound.** Keyless cosign certificates carry the workflow
  ref; re-running release signing from `main` produces a certificate the
  installer will refuse. Always dispatch from the release tag ref.
- **Unsigned historical releases are not installable with the new installer.**
  Only tags cut after signed-release support carry
  `checksums.txt.sigstore.json`; the installer intentionally fails closed on
  older releases.
