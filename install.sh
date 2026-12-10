#!/usr/bin/env bash
set -euo pipefail

ENGRAM_HOME="${ENGRAM_HOME:-$HOME/.engram}"
ENGRAM_REPO_SLUG="${ENGRAM_REPO_SLUG:-DenHafiz69/engram}"
ENGRAM_REPO="${ENGRAM_REPO:-https://github.com/${ENGRAM_REPO_SLUG}.git}"
ENGRAM_REF="${ENGRAM_REF:-main}"
ENGRAM_VERSION="${ENGRAM_VERSION:-latest}"
ENGRAM_FROM_SOURCE="${ENGRAM_FROM_SOURCE:-0}"
ENGRAM_RELEASE_URL="${ENGRAM_RELEASE_URL:-}"

ALREADY_INSTALLED=0
if [ -x "$ENGRAM_HOME/engram" ]; then
    ALREADY_INSTALLED=1
fi
INSTALL_ACTION="installed"

need_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "Error: required command '$1' not found in PATH." >&2
        exit 1
    fi
}

download_file() {
    local url="$1"
    local dest="$2"
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "$url" -o "$dest"
    elif command -v wget >/dev/null 2>&1; then
        wget -qO "$dest" "$url"
    else
        echo "Error: curl or wget is required to download Engram." >&2
        return 1
    fi
}

sha256_file() {
    local file="$1"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$file" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$file" | awk '{print $1}'
    else
        echo ""
    fi
}

detect_platform() {
    local raw_os raw_arch
    raw_os="$(uname -s | tr '[:upper:]' '[:lower:]')"
    raw_arch="$(uname -m)"

    case "$raw_os" in
        linux)  OS="linux" ;;
        darwin) OS="darwin" ;;
        *)      OS="" ;;
    esac

    case "$raw_arch" in
        x86_64|amd64)  ARCH="amd64" ;;
        arm64|aarch64) ARCH="arm64" ;;
        *)             ARCH="" ;;
    esac
}

install_prebuilt() {
    detect_platform
    if [ -z "$OS" ] || [ -z "$ARCH" ]; then
        return 1
    fi

    local asset="engram_${OS}_${ARCH}"
    local base_url="$ENGRAM_RELEASE_URL"
    if [ -z "$base_url" ]; then
        if [ "$ENGRAM_VERSION" = "latest" ]; then
            base_url="https://github.com/${ENGRAM_REPO_SLUG}/releases/latest/download"
        else
            base_url="https://github.com/${ENGRAM_REPO_SLUG}/releases/download/${ENGRAM_VERSION}"
        fi
    fi

    local expected=""
    if download_file "${base_url}/checksums.txt" "$TMP_DIR/checksums.txt" 2>/dev/null; then
        expected="$(awk -v name="$asset" '$2 == name {print $1}' "$TMP_DIR/checksums.txt")"
    fi

    if [ "$ALREADY_INSTALLED" = "1" ] && [ -n "$expected" ]; then
        local current
        current="$(sha256_file "$ENGRAM_HOME/engram")"
        if [ -n "$current" ] && [ "$current" = "$expected" ]; then
            INSTALL_ACTION="up_to_date"
            return 0
        fi
        echo "Newer Engram release detected; updating $ENGRAM_HOME/engram..."
        INSTALL_ACTION="updated"
    elif [ "$ALREADY_INSTALLED" = "1" ]; then
        echo "Updating prebuilt binary ($asset, $ENGRAM_VERSION)..."
        INSTALL_ACTION="updated"
    else
        echo "Downloading prebuilt binary ($asset, $ENGRAM_VERSION)..."
    fi

    if ! download_file "${base_url}/${asset}" "$TMP_DIR/engram" 2>/dev/null; then
        return 1
    fi

    if [ -n "$expected" ]; then
        local actual
        actual="$(sha256_file "$TMP_DIR/engram")"
        if [ -n "$actual" ]; then
            if [ "$expected" != "$actual" ]; then
                echo "Error: SHA-256 checksum mismatch for $asset!" >&2
                echo "  expected: $expected" >&2
                echo "  actual:   $actual" >&2
                exit 1
            fi
            echo "Verified SHA-256 checksum."
        fi
    fi

    chmod +x "$TMP_DIR/engram"
    mv "$TMP_DIR/engram" "$ENGRAM_HOME/engram"

    for f in persona.md workflow.md; do
        if [ ! -f "$ENGRAM_HOME/core/$f" ]; then
            download_file "https://raw.githubusercontent.com/${ENGRAM_REPO_SLUG}/${ENGRAM_REF}/core/$f" "$ENGRAM_HOME/core/$f" 2>/dev/null || true
        fi
    done

    return 0
}

install_from_source() {
    need_cmd git
    need_cmd go

    echo "Cloning Engram ($ENGRAM_REF)..."
    git clone --depth 1 --branch "$ENGRAM_REF" "$ENGRAM_REPO" "$TMP_DIR/engram-src" >/dev/null 2>&1

    echo "Building engram binary from source..."
    local src_ver
    src_ver="$(git -C "$TMP_DIR/engram-src" describe --tags --always 2>/dev/null || echo "dev")"
    (
        cd "$TMP_DIR/engram-src"
        go build -trimpath -ldflags="-s -w -X main.version=${src_ver}" -o "$TMP_DIR/engram" .
    )
    chmod +x "$TMP_DIR/engram"

    if [ "$ALREADY_INSTALLED" = "1" ]; then
        local current built
        current="$(sha256_file "$ENGRAM_HOME/engram")"
        built="$(sha256_file "$TMP_DIR/engram")"
        if [ -n "$current" ] && [ "$current" = "$built" ]; then
            INSTALL_ACTION="up_to_date"
        else
            mv "$TMP_DIR/engram" "$ENGRAM_HOME/engram"
            INSTALL_ACTION="updated"
        fi
    else
        mv "$TMP_DIR/engram" "$ENGRAM_HOME/engram"
        INSTALL_ACTION="installed"
    fi

    for f in persona.md workflow.md; do
        if [ ! -f "$ENGRAM_HOME/core/$f" ]; then
            cp "$TMP_DIR/engram-src/core/$f" "$ENGRAM_HOME/core/$f"
        fi
    done
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

mkdir -p "$ENGRAM_HOME/core"

if [ "$ENGRAM_FROM_SOURCE" = "1" ]; then
    install_from_source
elif ! install_prebuilt; then
    echo "Prebuilt binary unavailable for this platform/version; falling back to source build..."
    install_from_source
fi

if [ "$INSTALL_ACTION" = "up_to_date" ]; then
    echo "Engram is already up to date at $ENGRAM_HOME/engram ($("$ENGRAM_HOME/engram" -version 2>/dev/null || echo "installed"))."
    exit 0
fi

echo "Initializing database at $ENGRAM_HOME/engram.db..."
"$ENGRAM_HOME/engram" -dir "$ENGRAM_HOME" -init

if [ "$INSTALL_ACTION" = "updated" ]; then
    echo ""
    echo "Engram updated successfully! ($("$ENGRAM_HOME/engram" -version 2>/dev/null || echo "$ENGRAM_HOME/engram"))"
    echo "Restart or reload MCP servers in your AI client to use the new binary."
    exit 0
fi

cat <<EOF

Engram installed successfully! ($("$ENGRAM_HOME/engram" -version 2>/dev/null || echo "$ENGRAM_HOME/engram"))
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
