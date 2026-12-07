#!/bin/sh
# Remove rex-mission-control. Takes only its own line out of init.lua, so
# edits you made after installing stay; a symlinked init.lua stays a symlink.
set -eu
share="$HOME/.local/share/rex-mission-control"
config="${REX_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/rex/init.lua}"
line='dofile(os.getenv("HOME") .. "/.local/share/rex-mission-control/mission.lua") -- rex-mission-control'

if [ -f "$config" ]; then
  tmp=$(mktemp)
  grep -vxF "$line" "$config" > "$tmp" || true
  # If install added a line break before our line and our line was last,
  # take that break out too, so the file ends exactly as it did.
  if [ -f "$share/added-newline" ] && [ "$(tail -n1 "$config")" = "$line" ]; then
    perl -0777 -pe 's/\n\z//' "$tmp" > "$tmp.2" && mv "$tmp.2" "$tmp"
  fi
  if [ -f "$share/created-init-lua" ] && [ ! -s "$tmp" ]; then
    rm -f "$config"
  else
    cat "$tmp" > "$config"   # writes through a symlink instead of replacing it
  fi
  rm -f "$tmp"
fi
rm -f "$config.mission-backup" "$HOME/.local/bin/mission"
rm -rf "$share"
if [ -z "${MISSION_NO_RELOAD:-}" ] && command -v rex >/dev/null 2>&1; then
  rex config reload >/dev/null 2>&1 || true
fi
echo "rex-mission-control removed"
