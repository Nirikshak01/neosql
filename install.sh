#!/usr/bin/env bash
set -euo pipefail

REPO="${EMBER_REPO:-ember-db/ember}"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported arch: $ARCH"; exit 1 ;;
esac

VERSION="${EMBER_VERSION:-v0.1.0}"
URL="https://github.com/${REPO}/releases/download/${VERSION}/ember_${VERSION#v}_${OS}_${ARCH}.tar.gz"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "Downloading ember ${VERSION} (${OS}/${ARCH})..."
curl -fsSL "$URL" -o "$TMP/ember.tar.gz"
tar -xzf "$TMP/ember.tar.gz" -C "$TMP"

INSTALL_DIR="${EMBER_INSTALL_DIR:-/usr/local/bin}"
if [ -w "$INSTALL_DIR" ]; then
  mv "$TMP/ember" "$INSTALL_DIR/ember"
else
  sudo mv "$TMP/ember" "$INSTALL_DIR/ember"
fi
chmod +x "$INSTALL_DIR/ember"

echo "Installed ember to $INSTALL_DIR/ember"
echo "Run 'ember demo' to get started."
