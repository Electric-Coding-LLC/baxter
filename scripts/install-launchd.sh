#!/usr/bin/env bash
# Install an hourly CLI job only after the operator has tested this configuration.
set -euo pipefail
umask 077
if [[ $# != 2 || "$1" != /* || "$2" != /* || ! -x "$1" || ! -f "$2" ]]; then
  echo 'Usage: scripts/install-launchd.sh /absolute/path/to/latch /absolute/path/to/application.toml' >&2
  exit 2
fi
home="${LATCH_HOME_DIR:-${BAXTER_HOME_DIR:-$HOME}}"
if [[ -n "${BAXTER_LAUNCHD_LABEL:-}" && -z "${LATCH_LAUNCHD_LABEL:-}" ]]; then
  echo "Set LATCH_LAUNCHD_LABEL with a Latch label instead." >&2
  exit 2
fi
label="${LATCH_LAUNCHD_LABEL:-com.electriccoding.latch.recovery}"
[[ "$label" =~ ^com\.electriccoding\.latch\.recovery([.][a-zA-Z0-9-]+)*$ ]] || exit 2
domain="gui/$(id -u)"
dir="$home/Library/LaunchAgents"
legacy="${label/.latch./.baxter.}"
if [[ -e "$dir/$legacy.plist" || -L "$dir/$legacy.plist" ]] || launchctl print "$domain/$legacy" >/dev/null 2>&1; then
  echo "Uninstall $legacy before scheduling Latch." >&2
  exit 1
fi
logs="$home/Library/Logs/latch"
plist="$dir/$label.plist"
if [[ -e "$plist" || -L "$plist" ]] || launchctl print "$domain/$label" >/dev/null 2>&1; then
  echo "Job already installed. Uninstall this agent before replacing it." >&2
  exit 1
fi
# An interactive shell's password, AWS exports and PATH do not follow launchd.
env -i HOME="$home" PATH=/usr/bin:/bin "$1" -config "$2" app preflight
mkdir -p "$dir" "$logs"
temp="$(mktemp "$dir/.latch-XXXXXXXX")"
trap 'rm -f "$temp"' EXIT
plutil -create xml1 "$temp"
plutil -insert Label -string "$label" "$temp"
plutil -insert ProgramArguments -json '[]' "$temp"
index=0
for argument in "$1" -config "$2" app scheduled; do
  plutil -insert "ProgramArguments.$index" -string "$argument" "$temp"
  index=$((index+1))
done
plutil -insert EnvironmentVariables -json '{}' "$temp"
plutil -insert EnvironmentVariables.HOME -string "$home" "$temp"
plutil -insert EnvironmentVariables.LATCH_HOME_DIR -string "$home" "$temp"
plutil -insert RunAtLoad -bool true "$temp"
plutil -insert StartCalendarInterval -json '{"Minute":0}' "$temp"
plutil -insert ProcessType -string Background "$temp"
plutil -insert Umask -integer 63 "$temp"
plutil -insert StandardOutPath -string "$logs/$label.log" "$temp"
plutil -insert StandardErrorPath -string "$logs/$label.err" "$temp"
plutil -lint "$temp"
ln "$temp" "$plist"
if ! launchctl bootstrap "$domain" "$plist"; then
  rm -f "$plist"
  exit 1
fi
echo "Loaded $label for login and the top of each hour."
