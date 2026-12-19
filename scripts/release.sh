#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:-}"
if ! [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc[0-9]+)?$ ]]; then
  echo "Expected vX.Y.Z or vX.Y.Z-rcN" >&2
  exit 2
fi
dest="dist/$version"
mkdir -p dist
mkdir "$dest"
go test ./...
GOOS=darwin GOARCH=arm64 go build -trimpath -o "$dest/latch-darwin-arm64" ./cmd/latch
GOOS=linux GOARCH=amd64 go build -trimpath -o "$dest/latch-linux-amd64" ./cmd/latch
cp scripts/{install-launchd,uninstall-launchd}.sh application.example.toml "$dest/"
(cd "$dest" && shasum -a 256 ./* > SHA256SUMS)
