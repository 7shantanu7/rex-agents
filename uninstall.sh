#!/bin/sh
# Remove rex-mission-control and put init.lua back exactly as it was.
set -eu
share="$HOME/.local/share/rex-mission-control"
config="${REX_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/rex/init.lua}"

if [ -f "$share/created-init-lua" ]; then
  rm -f "$config"
elif [ -f "$config.mission-backup" ]; then
  mv "$config.mission-backup" "$config"
elif [ -f "$config" ]; then
  grep -vF 'rex-mission-control' "$config" > "$config.tmp" && mv "$config.tmp" "$config"
fi
rm -f "$HOME/.local/bin/mission"
rm -rf "$share"
if [ -z "${MISSION_NO_RELOAD:-}" ] && command -v rex >/dev/null 2>&1; then
  rex config reload >/dev/null 2>&1 || true
fi
echo "rex-mission-control removed"
