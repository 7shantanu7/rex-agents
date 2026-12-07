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
# Write a new file and move it into place: copying over a binary that is
# running (a docked list) keeps macOS's cached code signature, and the new
# binary is then killed at launch.
tmpbin="$bindir/.mission.$$"
trap 'rm -f "$tmpbin"' EXIT
if [ -n "${MISSION_BINARY:-}" ]; then
  cp "$MISSION_BINARY" "$tmpbin"
else
  (cd "$src" && go build -o "$tmpbin" ./cmd/mission)
fi
chmod 755 "$tmpbin"
mv -f "$tmpbin" "$bindir/mission"
cp "$src/rex/mission.lua" "$src/uninstall.sh" "$share/"

if [ -f "$config" ] && grep -qxF "$line" "$config"; then
  echo "init.lua already loads rex-mission-control"
else
  rm -f "$share/created-init-lua" "$share/added-newline"
  if [ -f "$config" ]; then
    cp -pL "$config" "$config.mission-backup"   # a safety copy; uninstall doesn't need it
    note="safety copy: $config.mission-backup"
    # Appending needs a line break first if the file doesn't end with one.
    if [ -s "$config" ] && [ "$(tail -c1 "$config" | od -An -c | tr -d ' ')" != '\n' ]; then
      printf '\n' >> "$config"
      : > "$share/added-newline"
    fi
  else
    : > "$share/created-init-lua"
    note="new file"
  fi
  printf '%s\n' "$line" >> "$config"   # >> writes through a symlink
  echo "added one line to $config ($note)"
fi

if [ -z "${MISSION_NO_RELOAD:-}" ] && command -v rex >/dev/null 2>&1; then
  rex config reload >/dev/null 2>&1 || echo "run \`rex config reload\` to load the shortcut"
fi
case ":$PATH:" in *":$bindir:"*) ;; *) echo "add $bindir to your PATH" ;; esac
echo "installed. Try: mission, mission watch, mission doctor. Shortcut: Cmd+Shift+M"
