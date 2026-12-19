#!/usr/bin/env bash
# Run from a trusted checkout. The upgrade test builds and executes both revisions.
set -euo pipefail
cd "$(dirname "$0")/.."
usage() {
  echo 'Usage: ./scripts/check.sh [--linux] [--base REVISION]'
}
linux=false
base=""
while (( $# )); do
  case "$1" in
    --linux) linux=true ;;
    --base) [[ -n "${2:-}" ]] || { usage >&2; exit 2; }; base="$2"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
  shift
done

head="$(git rev-parse HEAD)"
if [[ -z "$base" ]]; then
  base="$(git merge-base HEAD origin/main 2>/dev/null || echo HEAD^)"
  if [[ "$base" == "$head" ]]; then base=HEAD^; fi
fi
previous="$(git rev-parse --verify --end-of-options "$base^{commit}")" || {
  echo 'Fetch the previous revision or use --base with a trusted local commit.' >&2
  exit 1
}
scratch="$(mktemp -d "${TMPDIR:-/tmp}/latch-check.XXXXXXXX")"
trap 'rm -rf "$scratch"' EXIT
mkdir -p .latch/checks
log="$(mktemp .latch/checks/check.XXXXXXXX)"
echo "Check log: $log"
exec > >(tee "$log") 2>&1
echo "Revision: $head"
echo "Upgrade from: $previous"
git status --short
git archive --prefix=previous/ "$previous" | tar -xf - -C "$scratch"

if $linux; then
  echo 'Checking committed sources in Linux. Working tree edits are excluded.'
  git archive --prefix=current/ "$head" | tar -xf - -C "$scratch"
  version="$(awk '/^toolchain go/ {sub(/^go/, "", $2); print $2}' "$scratch/current/go.mod")"
  [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 1
  COPYFILE_DISABLE=1 tar --no-xattrs -cf - -C "$scratch" previous current |
    docker run --rm -i -w /check "golang:$version" bash -ec '
      tar -xf -
      cd current
      ./scripts/check-go.sh /check
    '
else
  if ! command -v go >/dev/null; then
    export PATH="$HOME/.local/share/latch/go/bin:$PATH"
  fi
  command -v go >/dev/null || { echo 'Install Go as described in CONTRIBUTING.md.' >&2; exit 1; }
  ./scripts/check-go.sh "$scratch"
  if [[ "$(uname -s)" == Darwin ]]; then
    ./scripts/smoke-launchd.sh
  else
    echo 'Skipped launchd. Run the full check on macOS before delivery.'
  fi
fi
echo 'Checks passed.'
