#!/usr/bin/env bash
# Exercise the installed plist without any real account, application or storage.
set -euo pipefail
cd "$(dirname "$0")/.."
scratch="$(mktemp -d "${TMPDIR:-/tmp}/baxter-smoke.XXXXXXXX")"
export BAXTER_HOME_DIR="$scratch"
export BAXTER_LAUNCHD_LABEL="com.electriccoding.baxter.recovery.test$$"
cleanup() {
  ./scripts/uninstall-launchd.sh
  rm -rf "$scratch"
}
trap cleanup EXIT
touch "$scratch/app config.toml"
cat > "$scratch/smoke" <<'SCRIPT'
#!/bin/sh
set -eu
test "$1" = "-config"
test "$2" = "$HOME/app config.toml"
test "$3" = "app"
if [ "$4" = preflight ]; then exit 0; fi
test "$4" = scheduled
touch "$HOME/ok"
SCRIPT
chmod 0700 "$scratch/smoke"
./scripts/install-launchd.sh "$scratch/smoke" "$scratch/app config.toml"
for ((n=0;n<30;n++)); do
  [[ -f "$scratch/ok" ]] && exit 0
  sleep 1
done
exit 1
