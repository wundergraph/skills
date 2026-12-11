#!/bin/sh
# Standalone installer for wg-skills (downloads SHA-256 verified GitHub Release binary).
# Stamped by tooling/generate-manifests.mjs from release-meta.json (v1.0.0).
set -eu

REPO="wundergraph/skills"
BIN="wg-skills"
VERSION="${1:-1.0.0}"
INSTALL_DIR="${WG_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

ARCHIVE="${BIN}_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/v${VERSION}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP}/checksums.txt"

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$TMP" && grep " ${ARCHIVE}\$" checksums.txt | sha256sum -c -)
elif command -v shasum >/dev/null 2>&1; then
  (cd "$TMP" && grep " ${ARCHIVE}\$" checksums.txt | shasum -a 256 -c -)
else
  echo "ERROR: neither sha256sum nor shasum is installed; refusing to install unverified binary." >&2
  exit 1
fi

tar -xzf "${TMP}/${ARCHIVE}" -C "$TMP"
mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMP}/${BIN}" "${INSTALL_DIR}/${BIN}"
echo "Installed ${BIN} v${VERSION} to ${INSTALL_DIR}/${BIN}"
