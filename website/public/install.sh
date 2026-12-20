#!/bin/sh
# AI Butler one-line installer for Linux and macOS.
#
# Usage:
#   curl -fsSL https://get.aibutler.dev | sh
#
# The installer:
#   1. resolves the latest signed GitHub release (or AIBUTLER_VERSION),
#   2. verifies checksums.txt with cosign keyless verification pinned to the
#      release workflow at that exact git tag,
#   3. verifies the release archive's SHA-256 against checksums.txt,
#   4. extracts the native aibutler binary into a user-local directory (no
#      sudo, no system paths), and
#   5. runs `aibutler up` to start the loopback UI and browser onboarding.
#
# Only documented downloads are used: the GitHub release assets for
# LumabyteCo/aibutler, and — only if cosign is not already on PATH — the
# pinned cosign v3.1.7 binary from sigstore/cosign (verified against the
# SHA-256 hard-coded below before execution). `aibutler up` may then download
# Ollama and local models using its own SHA-256-verified installer.
#
# Environment overrides:
#   AIBUTLER_VERSION=v0.9.0        install a specific release tag
#   AIBUTLER_INSTALL_DIR=...       install directory (default ~/.local/bin)
#   AIBUTLER_NO_UP=1               install only; do not run `aibutler up`
#   AIBUTLER_COSIGN=/path/to/bin   use this cosign binary instead of PATH/download
#   AIBUTLER_RELEASES_BASE_URL=... override release base URL (mirrors/testing)

set -eu

REPO="LumabyteCo/aibutler"
RELEASES_BASE="${AIBUTLER_RELEASES_BASE_URL:-https://github.com/${REPO}/releases}"
RELEASES_BASE="${RELEASES_BASE%/}"
case "$RELEASES_BASE" in
  https://*) ;;
  http://127.0.0.1*|http://localhost*|http://\[::1\]*) ;;
  *) printf 'aibutler installer: error: AIBUTLER_RELEASES_BASE_URL must use https://\n' >&2; exit 1 ;;
esac
COSIGN_VERSION="v3.1.7"
COSIGN_DOWNLOAD_BASE="https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}"
WORKFLOW_IDENTITY_BASE="https://github.com/${REPO}/.github/workflows/release.yml"
OIDC_ISSUER="https://token.actions.githubusercontent.com"

fail() {
  printf 'aibutler installer: error: %s\n' "$*" >&2
  exit 1
}

info() {
  printf 'aibutler installer: %s\n' "$*"
}

need() {
  command -v "$1" >/dev/null 2>&1 || fail "required command not found: $1"
}

need curl
need tar
need uname
need mktemp
need awk
need tr

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | awk '{print $NF}'
  else
    fail "no SHA-256 tool found (need sha256sum, shasum, or openssl)"
  fi
}

# Download from an HTTPS-only URL (used for the pinned cosign fallback).
fetch_https() {
  curl -fsSL --retry 3 --connect-timeout 15 \
    --proto '=https' --proto-redir '=https' "$@"
}

# Download from the release base. The default base is HTTPS; an explicit
# non-HTTPS override is only for local mirrors/tests.
fetch_release() {
  case "$RELEASES_BASE" in
    https://*)
      curl -fsSL --retry 3 --connect-timeout 15 \
        --proto '=https' --proto-redir '=https' "$@"
      ;;
    *)
      curl -fsSL --retry 3 --connect-timeout 15 "$@"
      ;;
  esac
}

resolve_effective_url() {
  case "$RELEASES_BASE" in
    https://*)
      curl -fsSLI --retry 3 --connect-timeout 15 \
        --proto '=https' --proto-redir '=https' \
        -o /dev/null -w '%{url_effective}' "$1"
      ;;
    *)
      curl -fsSLI --retry 3 --connect-timeout 15 \
        -o /dev/null -w '%{url_effective}' "$1"
      ;;
  esac
}

NEEDED_OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$NEEDED_OS" in
  linux|darwin) ;;
  mingw*|msys*|cygwin*)
    fail "Windows detected — use the PowerShell installer: irm https://get.aibutler.dev/install.ps1 | iex"
    ;;
  *)
    fail "unsupported OS: $NEEDED_OS (Linux and macOS are supported by this installer)"
    ;;
esac

MACHINE=$(uname -m)
case "${NEEDED_OS}-${MACHINE}" in
  linux-x86_64|linux-amd64)
    OS=linux
    ARCH=amd64
    ;;
  linux-aarch64|linux-arm64)
    OS=linux
    ARCH=arm64
    ;;
  linux-armv7l|linux-armv7|linux-armhf)
    OS=linux
    ARCH=armv7
    ;;
  linux-riscv64)
    OS=linux
    ARCH=riscv64
    ;;
  darwin-x86_64|darwin-amd64)
    OS=darwin
    ARCH=amd64
    ;;
  darwin-arm64|darwin-aarch64)
    OS=darwin
    ARCH=arm64
    ;;
  *)
    fail "unsupported platform: ${NEEDED_OS}/${MACHINE}"
    ;;
esac

# Pinned cosign v3.1.7 release assets and SHA-256s (from
# https://github.com/sigstore/cosign/releases/download/v3.1.7/cosign_checksums.txt).
COSIGN_ASSET=""
COSIGN_SHA=""
case "${OS}-${ARCH}" in
  linux-amd64)
    COSIGN_ASSET="cosign-linux-amd64"
    COSIGN_SHA="51c91de4d1a42872db0067b48518175e8cb08f6c1d53c21bdc8cb1c552f53afe"
    ;;
  linux-arm64)
    COSIGN_ASSET="cosign-linux-arm64"
    COSIGN_SHA="c84ae4e7cf6e53144927a255cc74f160d737d916332d2e78eec681ec33b90977"
    ;;
  linux-armv7)
    COSIGN_ASSET="cosign-linux-arm"
    COSIGN_SHA="7dd158cb3845c25ff11f5c77b5aaaba22aa8cfeba4c891df0b7480127aca96ad"
    ;;
  linux-riscv64)
    COSIGN_ASSET="cosign-linux-riscv64"
    COSIGN_SHA="34dec4796120cf7518ba0bff7f3abafe9e02867028f81cdfedc62acd3a40d8c4"
    ;;
  darwin-amd64)
    COSIGN_ASSET="cosign-darwin-amd64"
    COSIGN_SHA="95e7b4de8ede9874d7e3550e80ba792341490fa6ad33b8dd704dec9fa86943b6"
    ;;
  darwin-arm64)
    COSIGN_ASSET="cosign-darwin-arm64"
    COSIGN_SHA="b631fe3891235e5359c0564b789b958862b36cb16ef476954caac7e57c150522"
    ;;
esac

VERSION="${AIBUTLER_VERSION:-}"
if [ -n "$VERSION" ]; then
  VERSION="${VERSION#v}"
  VERSION="${VERSION#V}"
  case "$VERSION" in
    ''|*[!A-Za-z0-9._-]*) fail "invalid AIBUTLER_VERSION: ${AIBUTLER_VERSION:-}" ;;
  esac
  TAG="v${VERSION}"
else
  EFFECTIVE_URL=$(resolve_effective_url "${RELEASES_BASE}/latest") ||
    fail "could not resolve the latest AI Butler release from ${RELEASES_BASE}/latest"
  TAG="${EFFECTIVE_URL##*/}"
  case "$TAG" in
    v*) VERSION="${TAG#v}" ;;
    *) fail "could not determine release tag from ${EFFECTIVE_URL}" ;;
  esac
  case "$VERSION" in
    ''|*[!A-Za-z0-9._-]*) fail "invalid release tag resolved from ${EFFECTIVE_URL}" ;;
  esac
fi

TMPDIR_BASE="${TMPDIR:-/tmp}"
TMP=$(mktemp -d "${TMPDIR_BASE%/}/aibutler-install.XXXXXX") ||
  fail "could not create a temporary directory"
# shellcheck disable=SC2064
trap "rm -rf '$TMP'" 0 1 2 15

ARCHIVE="aibutler_${VERSION}_${OS}_${ARCH}.tar.gz"

# Resolve cosign: explicit override, existing PATH binary, or pinned download.
COSIGN_BIN="${AIBUTLER_COSIGN:-}"
if [ -n "$COSIGN_BIN" ]; then
  [ -x "$COSIGN_BIN" ] || fail "AIBUTLER_COSIGN is not executable: ${COSIGN_BIN}"
elif command -v cosign >/dev/null 2>&1; then
  COSIGN_BIN=$(command -v cosign)
else
  [ -n "$COSIGN_ASSET" ] ||
    fail "cosign not found and no pinned cosign build exists for ${OS}/${ARCH}; install cosign from https://docs.sigstore.dev/cosign/system_config/installation/ and rerun"
  info "cosign not found — downloading pinned cosign ${COSIGN_VERSION} (SHA-256 verified)"
  COSIGN_BIN="${TMP}/cosign"
  fetch_https -o "$COSIGN_BIN" "${COSIGN_DOWNLOAD_BASE}/${COSIGN_ASSET}" ||
    fail "could not download cosign ${COSIGN_VERSION}"
  COSIGN_ACTUAL=$(sha256_file "$COSIGN_BIN" | tr 'A-F' 'a-f')
  [ "$COSIGN_ACTUAL" = "$COSIGN_SHA" ] ||
    fail "cosign download SHA-256 mismatch (got ${COSIGN_ACTUAL}, want ${COSIGN_SHA})"
  chmod 0755 "$COSIGN_BIN" || fail "could not make cosign executable"
fi

info "Installing AI Butler ${TAG} (${OS}/${ARCH})"

fetch_release -o "${TMP}/checksums.txt" "${RELEASES_BASE}/download/${TAG}/checksums.txt" ||
  fail "could not download checksums.txt for ${TAG}"
fetch_release -o "${TMP}/checksums.txt.sigstore.json" \
  "${RELEASES_BASE}/download/${TAG}/checksums.txt.sigstore.json" ||
  fail "release ${TAG} is not signed (missing checksums.txt.sigstore.json)"

info "Verifying cosign keyless signature (release.yml@refs/tags/${TAG})"
if ! "$COSIGN_BIN" verify-blob \
  --bundle "${TMP}/checksums.txt.sigstore.json" \
  --certificate-identity "${WORKFLOW_IDENTITY_BASE}@refs/tags/${TAG}" \
  --certificate-oidc-issuer "${OIDC_ISSUER}" \
  "${TMP}/checksums.txt" >"${TMP}/cosign-verify.log" 2>&1; then
  cat "${TMP}/cosign-verify.log" >&2 || true
  fail "cosign signature verification failed for ${TAG}"
fi
info "Signature verified"

EXPECTED=$(awk -v f="$ARCHIVE" '$2 == f || $2 == ("*" f) {print $1; exit}' "${TMP}/checksums.txt")
[ -n "$EXPECTED" ] || fail "checksums.txt has no entry for ${ARCHIVE}"

fetch_release -o "${TMP}/${ARCHIVE}" "${RELEASES_BASE}/download/${TAG}/${ARCHIVE}" ||
  fail "could not download ${ARCHIVE}"

ACTUAL=$(sha256_file "${TMP}/${ARCHIVE}" | tr 'A-F' 'a-f')
EXPECTED=$(printf '%s' "$EXPECTED" | tr 'A-F' 'a-f')
[ "$ACTUAL" = "$EXPECTED" ] ||
  fail "SHA-256 mismatch for ${ARCHIVE} (got ${ACTUAL}, want ${EXPECTED})"
info "Archive checksum verified"

mkdir -p "${TMP}/unpack"
tar -xzf "${TMP}/${ARCHIVE}" -C "${TMP}/unpack" ||
  fail "could not extract ${ARCHIVE}"
BINARY="${TMP}/unpack/aibutler"
[ -f "$BINARY" ] || fail "archive did not contain the aibutler binary"

if [ -z "${AIBUTLER_INSTALL_DIR:-}" ] && [ -z "${HOME:-}" ]; then
  fail "HOME is unset; set AIBUTLER_INSTALL_DIR to a user-writable directory"
fi
INSTALL_DIR="${AIBUTLER_INSTALL_DIR:-${HOME}/.local/bin}"
case "$INSTALL_DIR" in
  /bin|/sbin|/usr/bin|/usr/local/bin|/usr/sbin)
    fail "refusing to install into system directory ${INSTALL_DIR} (no sudo; choose a user-writable directory with AIBUTLER_INSTALL_DIR)"
    ;;
esac
mkdir -p "$INSTALL_DIR" 2>/dev/null || fail "cannot create install directory: ${INSTALL_DIR} (set AIBUTLER_INSTALL_DIR)"
[ -w "$INSTALL_DIR" ] || fail "install directory is not writable: ${INSTALL_DIR} (set AIBUTLER_INSTALL_DIR)"

DEST="${INSTALL_DIR}/aibutler"
TMP_DEST="${INSTALL_DIR}/.aibutler.tmp.$$"
cp "$BINARY" "$TMP_DEST" || fail "could not copy binary into ${INSTALL_DIR}"
chmod 0755 "$TMP_DEST" || { rm -f "$TMP_DEST"; fail "could not make binary executable"; }
mv -f "$TMP_DEST" "$DEST" || { rm -f "$TMP_DEST"; fail "could not replace ${DEST}"; }

if ! VERSION_OUT=$("$DEST" version 2>&1); then
  fail "installed binary failed to run: ${VERSION_OUT}"
fi
info "Installed ${DEST} (${VERSION_OUT})"

case ":${PATH:-}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    info "Add ${INSTALL_DIR} to your PATH: export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac

if [ "${AIBUTLER_NO_UP:-0}" = "1" ]; then
  info "Skipping 'aibutler up' (AIBUTLER_NO_UP=1)"
  exit 0
fi

info "Starting AI Butler (first run may download Ollama and a local model)..."
"$DEST" up "$@"
