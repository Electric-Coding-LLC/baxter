#!/usr/bin/env bash
set -euo pipefail
home="${LATCH_HOME_DIR:-${BAXTER_HOME_DIR:-$HOME}}"
label="${LATCH_LAUNCHD_LABEL:-${BAXTER_LAUNCHD_LABEL:-com.electriccoding.latch.recovery}}"
[[ "$label" =~ ^com\.electriccoding\.(latch|baxter)\.recovery([.][a-zA-Z0-9-]+)*$ ]] || exit 2
target="gui/$(id -u)/$label"
if launchctl print "$target" >/dev/null 2>&1; then
  launchctl bootout "$target"
fi
rm -f "$home/Library/LaunchAgents/$label.plist"
echo "Removed $label. Backups and configuration were preserved."
