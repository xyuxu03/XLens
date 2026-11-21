#!/usr/bin/env bash
# XLens production installer: copies the binary, data bundle, config and
# systemd unit into place with 0600 permissions on sensitive files.
#
# Usage: sudo ./install.sh
# Re-runnable: overwrites the binary and data bundle, preserves config.
set -euo pipefail

INSTALL_BIN=/opt/xlens/xlens
DATA_DIR=/var/lib/xlens
CONFIG_DIR=/var/lib/xlens/config
SERVICE=/etc/systemd/system/xlens.service

echo "XLens installer"

if [[ "$(id -u)" -ne 0 ]]; then
  echo "error: run as root (sudo ./install.sh)" >&2
  exit 1
fi

# Resolve the package root (script's own directory).
PKG_ROOT="$(cd "$(dirname "$0")" && pwd)"

echo "→ installing binary to $INSTALL_BIN"
mkdir -p "$(dirname "$INSTALL_BIN")"
install -m 0755 "$PKG_ROOT/xlens" "$INSTALL_BIN"

echo "→ installing data bundle to $DATA_DIR/data"
mkdir -p "$DATA_DIR"
# Copy rule data and nuclei-templates; preserve directory structure.
if [[ -d "$PKG_ROOT/data" ]]; then
  rm -rf "$DATA_DIR/data.new"
  cp -r "$PKG_ROOT/data" "$DATA_DIR/data.new"
  # Atomic-ish swap: move old aside, move new in, remove old.
  if [[ -d "$DATA_DIR/data" ]]; then
    mv "$DATA_DIR/data" "$DATA_DIR/data.old"
  fi
  mv "$DATA_DIR/data.new" "$DATA_DIR/data"
  rm -rf "$DATA_DIR/data.old"
fi

echo "→ installing config to $CONFIG_DIR/config.yaml"
mkdir -p "$CONFIG_DIR"
# Preserve existing config; only install the default on first install.
if [[ ! -f "$CONFIG_DIR/config.yaml" ]]; then
  install -m 0600 "$PKG_ROOT/config.yaml" "$CONFIG_DIR/config.yaml"
  echo "  (first install: default config installed)"
else
  echo "  (existing config preserved)"
fi

echo "→ installing systemd unit to $SERVICE"
install -m 0644 "$PKG_ROOT/xlens.service" "$SERVICE"

echo "→ tightening permissions"
# Database, WAL, SHM, auth-secret and config must be 0600.
chmod 0600 "$CONFIG_DIR/config.yaml" 2>/dev/null || true
find "$DATA_DIR" -maxdepth 1 -type f \( -name 'xlens.db' -o -name 'xlens.db-wal' -o -name 'xlens.db-shm' -o -name 'auth-secret' \) -exec chmod 0600 {} + 2>/dev/null || true
# Rule data and templates are data, not secrets: 0644 is fine, but the
# directory tree should not be world-writable.
find "$DATA_DIR/data" -type d -exec chmod 0755 {} + 2>/dev/null || true
find "$DATA_DIR/data" -type f -exec chmod 0644 {} + 2>/dev/null || true

echo "→ reloading systemd"
systemctl daemon-reload
systemctl enable xlens 2>/dev/null || true

echo ""
echo "XLens installed. Next steps:"
echo "  sudo systemctl start xlens"
echo "  journalctl -u xlens -f   # watch startup"
echo "  open http://127.0.0.1:8080/   # register the first system_admin"
echo ""
echo "To upgrade: re-run this script after extracting a newer package."
