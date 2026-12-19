#!/usr/bin/env bash
# Build a local package from a clean, committed revision. Only --tag updates the remote.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:-}"
tag=false
if [[ $# == 2 && "$2" == --tag && "$version" != *-rc* ]]; then tag=true; fi
if [[ ( $# != 1 && "$tag" != true ) || ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc[0-9]+)?$ ]]; then
  echo 'Usage: ./scripts/release.sh vX.Y.Z-rcN | vX.Y.Z [--tag]' >&2
  exit 2
fi

dest="dist/$version"
mkdir -p dist
if [[ -e "$dest" || -L "$dest" ]]; then
  echo "Refusing to replace $dest" >&2
  exit 1
fi
head="$(git rev-parse HEAD)"
revision="$head"
check_source() {
  local status
  status="$(git status --porcelain)"
  if [[ -n "$status" || "$(git rev-parse HEAD)" != "$head" ]]; then
    echo 'The checkout must stay clean and on the same revision throughout the build.' >&2
    exit 1
  fi
}
check_source
if $tag; then
  # Build the public commit even when this Mac has local-only delivery notes.
  [[ "$(uname -s)" == Darwin ]] || { echo 'Tag releases from macOS.' >&2; exit 1; }
  git fetch --no-tags origin refs/heads/main
  revision="$(git rev-parse FETCH_HEAD)"
  if ! git diff --quiet "$revision" "$head" -- . ':(exclude)AGENTS.md'; then
    echo 'Release sources must match origin/main.' >&2
    exit 1
  fi
  existing="$(git ls-remote origin "refs/tags/$version")"
  if [[ -n "$existing" ]]; then
    echo "Tag $version already exists." >&2
    exit 1
  fi
  ./scripts/check.sh --base "$revision^"
else
  ./scripts/check.sh
fi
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

if $tag; then
  remote="$(git ls-remote --exit-code origin refs/heads/main)"
  if [[ "${remote%%[[:space:]]*}" != "$revision" ]]; then
    echo 'Remote main changed during the build. Package retained, no tag pushed.' >&2
    exit 1
  fi
  git push --no-follow-tags origin "$revision:refs/tags/$version"
  remote="$(git ls-remote --exit-code origin "refs/tags/$version")"
  [[ "${remote%%[[:space:]]*}" == "$revision" ]] || { echo 'Tag verification failed.' >&2; exit 1; }
  echo "Verified $version on origin at $revision"
fi
