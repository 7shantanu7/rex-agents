#!/bin/sh
# Install rex-mission-control: the mission binary, the Rex shortcut, and one line in init.lua.
# Run from a clone of the repository. Needs Go 1.26+ (or MISSION_BINARY=path to a built binary).
set -eu
src=$(cd "$(dirname "$0")" && pwd)
share="$HOME/.local/share/rex-mission-control"
bindir="$HOME/.local/bin"
config="${REX_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/rex/init.lua}"
line='dofile(os.getenv("HOME") .. "/.local/share/rex-mission-control/mission.lua") -- rex-mission-control'

mkdir -p "$share" "$bindir" "$(dirname "$config")"
if [ -n "${MISSION_BINARY:-}" ]; then
  cp "$MISSION_BINARY" "$bindir/mission"
else
  (cd "$src" && go build -o "$bindir/mission" ./cmd/mission)
fi
cp "$src/rex/mission.lua" "$src/uninstall.sh" "$share/"

if [ -f "$config" ] && grep -qF 'rex-mission-control' "$config"; then
  echo "init.lua already loads rex-mission-control"
else
  if [ -f "$config" ]; then
    [ -f "$config.mission-backup" ] || cp -p "$config" "$config.mission-backup"
    note="backup: $config.mission-backup"
  else
    : > "$share/created-init-lua"
    note="new file; uninstall removes it"
  fi
  # Keep the file ending exactly as it was, plus our line.
  if [ -s "$config" ] && [ "$(tail -c1 "$config" | od -An -c | tr -d ' ')" != '\n' ]; then
    printf '\n' >> "$config"
  fi
  printf '%s\n' "$line" >> "$config"
  echo "added one line to $config ($note)"
fi

if [ -z "${MISSION_NO_RELOAD:-}" ] && command -v rex >/dev/null 2>&1; then
  rex config reload >/dev/null 2>&1 || echo "run \`rex config reload\` to load the shortcut"
fi
case ":$PATH:" in *":$bindir:"*) ;; *) echo "add $bindir to your PATH" ;; esac
echo "installed. Try: mission, mission watch, mission doctor. Shortcut: Cmd+Shift+M"
