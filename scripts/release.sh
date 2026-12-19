#!/usr/bin/env bash
# Build a local package from a clean, committed revision. Never push or install.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:-}"
if [[ $# != 1 || ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc[0-9]+)?$ ]]; then
  echo 'Usage: ./scripts/release.sh vX.Y.Z[-rcN]' >&2
  exit 2
fi

dest="dist/$version"
mkdir -p dist
if [[ -e "$dest" || -L "$dest" ]]; then
  echo "Refusing to replace $dest" >&2
  exit 1
fi
revision="$(git rev-parse HEAD)"
check_source() {
  local status
  status="$(git status --porcelain)"
  if [[ -n "$status" || "$(git rev-parse HEAD)" != "$revision" ]]; then
    echo 'The checkout must stay clean and on the same revision throughout the build.' >&2
    exit 1
  fi
}
check_source
./scripts/check.sh
check_source

if ! command -v go >/dev/null; then
  export PATH="$HOME/.local/share/latch/go/bin:$PATH"
fi
stage="$PWD/dist/.$version.build"
mkdir "$stage"
trap 'rm -rf "$stage"' EXIT
if [[ -e "$dest" || -L "$dest" ]]; then
  echo "Refusing to replace $dest" >&2
  exit 1
fi
mkdir "$stage/package" "$stage/source"
git archive "$revision" | tar -xf - -C "$stage/source"
(
  cd "$stage/source"
  export GOWORK=off CGO_ENABLED=0
  GOOS=darwin GOARCH=arm64 go build -trimpath -o ../package/latch-darwin-arm64 ./cmd/latch
  GOOS=linux GOARCH=amd64 go build -trimpath -o ../package/latch-linux-amd64 ./cmd/latch
  cp scripts/{install-launchd,uninstall-launchd}.sh application.example.toml ../package/
  cd ../package
  printf '%s\n' "$revision" > REVISION
  shasum -a 256 REVISION latch-darwin-arm64 latch-linux-amd64 install-launchd.sh uninstall-launchd.sh application.example.toml > SHA256SUMS
  shasum -a 256 -c SHA256SUMS
)
check_source
mv "$stage/package" "$dest"
echo "Built $dest from $revision"
