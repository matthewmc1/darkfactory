#!/usr/bin/env bash
# darkfactory Desktop Workstation Setup (macOS & Linux)
# Installs the `df` CLI, verifies local prerequisites, and optionally saves your remote Tailscale gateway URL.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
REMOTE_URL="${1:-}"

echo "==> Building darkfactory (embedded Desktop/Mobile PWA + df CLI)"
cd "$ROOT"
if [ ! -d "web/node_modules" ]; then
  npm --prefix web ci --no-audit --no-fund || npm --prefix web install --no-audit --no-fund
fi
make build

mkdir -p "$INSTALL_DIR"
cp "$ROOT/bin/df" "$INSTALL_DIR/df"
chmod +x "$INSTALL_DIR/df"

mkdir -p "$HOME/.darkfactory"
if [ -n "$REMOTE_URL" ]; then
  cat > "$HOME/.darkfactory/desktop.env" <<EOF
# Source this file in your shell profile (~/.zshrc or ~/.bashrc):
#   source "\$HOME/.darkfactory/desktop.env"
export DARKFACTORY_URL="${REMOTE_URL}"
EOF
  chmod 600 "$HOME/.darkfactory/desktop.env"
  echo "==> Saved remote gateway URL to ~/.darkfactory/desktop.env"
fi

echo "==> Running desktop diagnostics"
"$INSTALL_DIR/df" doctor --local

echo
echo "Setup complete."
echo "  • Ensure $INSTALL_DIR is on your PATH"
echo "  • Local desktop dev mode:   df dev --listen 127.0.0.1:8443"
echo "  • Remote host diagnostics:  df doctor --remote https://<host>.<tailnet>.ts.net"
echo "  • Remote CLI example:       DARKFACTORY_URL=https://<host>.<tailnet>.ts.net df task ready"
