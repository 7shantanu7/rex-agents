#!/bin/sh
# Install then uninstall into a temp HOME and check init.lua comes back byte-for-byte.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d); trap 'chmod -R u+w "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
# Build once with the real HOME (and its Go module cache), then install that binary.
(cd "$here" && go build -o "$tmp/mission" ./cmd/mission)
export MISSION_BINARY="$tmp/mission"
export HOME="$tmp/home" MISSION_NO_RELOAD=1
mkdir -p "$HOME/.config/rex"
export REX_CONFIG="$HOME/.config/rex/init.lua"
printf -- '-- my config\nrex.bind("cmd+d", "pane.split")\n' > "$REX_CONFIG"
cp "$REX_CONFIG" "$tmp/orig.lua"

sh "$here/install.sh" >/dev/null
[ -x "$HOME/.local/bin/mission" ] || { echo "FAIL: binary not installed"; exit 1; }
grep -q 'rex-mission-control' "$REX_CONFIG" || { echo "FAIL: init.lua not changed"; exit 1; }
sh "$here/install.sh" >/dev/null   # second install must not add a second line
[ "$(grep -c 'rex-mission-control' "$REX_CONFIG")" = 1 ] || { echo "FAIL: line added twice"; exit 1; }

sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
cmp -s "$REX_CONFIG" "$tmp/orig.lua" || { echo "FAIL: init.lua differs after uninstall"; diff "$tmp/orig.lua" "$REX_CONFIG"; exit 1; }
[ ! -e "$HOME/.local/bin/mission" ] || { echo "FAIL: binary left behind"; exit 1; }

# No init.lua before install: uninstall removes the one install created.
rm "$REX_CONFIG"
sh "$here/install.sh" >/dev/null
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
[ ! -e "$REX_CONFIG" ] || { echo "FAIL: created init.lua left behind"; exit 1; }
echo PASS
