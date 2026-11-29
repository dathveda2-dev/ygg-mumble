#!/usr/bin/env bash
set -euo pipefail

DEFAULT_HOST="${1:-}"
DEFAULT_PORT="${2:-64738}"

echo "==> Running unit tests..."
go test -v ./...

echo "==> Building Linux preview binary..."
mkdir -p dist
go build -o dist/ygg-mumble-linux ./cmd/ygg-mumble

echo "==> Cross-compiling Windows binary (dist/YggMumble.exe)..."
LDFLAGS="-s -w -H=windowsgui"
if [[ -n "$DEFAULT_HOST" ]]; then
  LDFLAGS="$LDFLAGS -X ygg-mumble-win/internal/config.BuildDefaultHost=$DEFAULT_HOST"
fi
if [[ -n "$DEFAULT_PORT" ]]; then
  LDFLAGS="$LDFLAGS -X ygg-mumble-win/internal/config.BuildDefaultPort=$DEFAULT_PORT"
fi

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="$LDFLAGS" -o dist/YggMumble.exe ./cmd/ygg-mumble

echo "==> Done!"
ls -lh dist/YggMumble.exe dist/ygg-mumble-linux
