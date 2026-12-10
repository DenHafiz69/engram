#!/usr/bin/env bash
set -euo pipefail

ENGRAM_HOME="${ENGRAM_HOME:-$HOME/.engram}"
ENGRAM_REPO="${ENGRAM_REPO:-https://github.com/DenHafiz69/engram.git}"
ENGRAM_REF="${ENGRAM_REF:-main}"

need_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "Error: required command '$1' not found in PATH." >&2
        exit 1
    fi
}

need_cmd git
need_cmd go

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Cloning Engram ($ENGRAM_REF)..."
git clone --depth 1 --branch "$ENGRAM_REF" "$ENGRAM_REPO" "$TMP_DIR/engram" >/dev/null 2>&1

mkdir -p "$ENGRAM_HOME/core"

echo "Building engram binary..."
(
    cd "$TMP_DIR/engram"
    go build -trimpath -ldflags="-s -w" -o "$ENGRAM_HOME/engram" .
)
chmod +x "$ENGRAM_HOME/engram"

for f in persona.md workflow.md; do
    if [ ! -f "$ENGRAM_HOME/core/$f" ]; then
        cp "$TMP_DIR/engram/core/$f" "$ENGRAM_HOME/core/$f"
    fi
done

echo "Initializing database at $ENGRAM_HOME/engram.db..."
"$ENGRAM_HOME/engram" -dir "$ENGRAM_HOME" -init

cat <<EOF

Engram installed successfully!
  Binary: $ENGRAM_HOME/engram
  DB:     $ENGRAM_HOME/engram.db
  Core:   $ENGRAM_HOME/core/{persona.md,workflow.md}

Add this entry to your MCP client config (e.g. ~/.gemini/config/mcp_config.json):

{
  "mcpServers": {
    "engram": {
      "command": "$ENGRAM_HOME/engram",
      "args": []
    }
  }
}
EOF
