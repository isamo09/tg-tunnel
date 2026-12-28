#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p dist
python3 scripts/desktop-icon.py dist/icons
go install github.com/tc-hib/go-winres@v0.3.3
"$(go env GOPATH)/bin/go-winres" simply --arch amd64,arm64 --icon dist/icons/icon.png --out cmd/tg-tunnel/rsrc --product-name "TG Tunnel" --file-description "TG Tunnel"
for target in linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  ext=""; if [[ "$os" == windows ]]; then ext=".exe"; fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w" -o "dist/tg-tunnel-$os-$arch$ext" ./cmd/tg-tunnel
done
