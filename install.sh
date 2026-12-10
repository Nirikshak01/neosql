#!/usr/bin/env bash
set -euo pipefail

REPO="${NEOSQL_REPO:-Nirikshak01/neosql-ui}"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported arch: $ARCH"; exit 1 ;;
esac

VERSION="${NEOSQL_VERSION:-v0.1.0}"
URL="https://github.com/${REPO}/releases/download/${VERSION}/neosql_${VERSION#v}_${OS}_${ARCH}.tar.gz"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "Downloading neosql ${VERSION} (${OS}/${ARCH})..."
curl -fsSL "$URL" -o "$TMP/neosql.tar.gz"
tar -xzf "$TMP/neosql.tar.gz" -C "$TMP"

INSTALL_DIR="${NEOSQL_INSTALL_DIR:-/usr/local/bin}"
if [ -w "$INSTALL_DIR" ]; then
  mv "$TMP/neosql" "$INSTALL_DIR/neosql"
else
  sudo mv "$TMP/neosql" "$INSTALL_DIR/neosql"
fi
chmod +x "$INSTALL_DIR/neosql"

echo "Installed neosql to $INSTALL_DIR/neosql"
echo "Run 'neosql demo' to get started."
