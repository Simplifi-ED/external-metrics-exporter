#!/usr/bin/env bash
# Backward-compatible wrapper — prefer test/kind/setup.sh (macOS + Linux).
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec bash "$SCRIPT_DIR/setup.sh" "$@"
