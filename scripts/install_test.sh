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

# Edits made after install survive uninstall.
printf -- '-- my config\n' > "$REX_CONFIG"; cp "$REX_CONFIG" "$tmp/orig.lua"
sh "$here/install.sh" >/dev/null
printf 'rex.bind("cmd+e", "pane.zoom")\n' >> "$REX_CONFIG"
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
grep -q 'cmd+e' "$REX_CONFIG" || { echo "FAIL: user edit after install was lost"; exit 1; }
grep -q 'rex-mission-control' "$REX_CONFIG" && { echo "FAIL: our line left behind"; exit 1; }
printf -- '-- my config\nrex.bind("cmd+e", "pane.zoom")\n' > "$tmp/want.lua"
cmp -s "$REX_CONFIG" "$tmp/want.lua" || { echo "FAIL: file not as expected"; diff "$tmp/want.lua" "$REX_CONFIG"; exit 1; }

# A file without a trailing newline comes back without one.
printf -- '-- no newline' > "$REX_CONFIG"; cp "$REX_CONFIG" "$tmp/orig.lua"
sh "$here/install.sh" >/dev/null
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
cmp -s "$REX_CONFIG" "$tmp/orig.lua" || { echo "FAIL: missing final newline not restored"; od -c "$REX_CONFIG" | tail -2; exit 1; }

# A symlinked init.lua stays a symlink, and the target is restored.
mkdir -p "$tmp/dotfiles"; printf -- '-- dotfiles\n' > "$tmp/dotfiles/init.lua"; cp "$tmp/dotfiles/init.lua" "$tmp/orig.lua"
rm -f "$REX_CONFIG"; ln -s "$tmp/dotfiles/init.lua" "$REX_CONFIG"
sh "$here/install.sh" >/dev/null
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
[ -L "$REX_CONFIG" ] || { echo "FAIL: symlink replaced by a file"; exit 1; }
cmp -s "$tmp/dotfiles/init.lua" "$tmp/orig.lua" || { echo "FAIL: symlink target not restored"; exit 1; }

# A file install created but the user then filled is kept, minus our line.
rm -f "$REX_CONFIG"
sh "$here/install.sh" >/dev/null
printf 'rex.bind("cmd+e", "pane.zoom")\n' >> "$REX_CONFIG"
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
[ -f "$REX_CONFIG" ] && grep -q 'cmd+e' "$REX_CONFIG" && ! grep -q 'rex-mission-control' "$REX_CONFIG" || { echo "FAIL: filled created file deleted or not cleaned"; exit 1; }

# A commented-out mention doesn't stop install.
printf -- '-- old: rex-mission-control was here\n' > "$REX_CONFIG"
sh "$here/install.sh" >/dev/null
grep -q '^dofile(.*-- rex-mission-control$' "$REX_CONFIG" || { echo "FAIL: commented mention skipped install"; exit 1; }
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
# Reinstalling over a binary that has run must leave one macOS will run:
# copying over the same file keeps a stale code signature and the new
# binary is killed at launch.
sh "$here/install.sh" >/dev/null
"$HOME/.local/bin/mission" version >/dev/null || { echo "FAIL: first install doesn't run"; exit 1; }
(cd "$here" && go build -ldflags "-X main.version=second" -o "$tmp/mission2" ./cmd/mission)
printf '#!/bin/sh\nsleep 5\n' > "$tmp/slowrex"; chmod +x "$tmp/slowrex"
REX_BIN="$tmp/slowrex" "$HOME/.local/bin/mission" doctor >/dev/null 2>&1 & running=$!  # a copy still running, like a docked list
sleep 1
MISSION_BINARY="$tmp/mission2" sh "$here/install.sh" >/dev/null
got="$("$HOME/.local/bin/mission" version 2>/dev/null)"
kill "$running" 2>/dev/null || true; wait "$running" 2>/dev/null || true
[ "$got" = "mission second" ] || { echo "FAIL: new binary killed or not installed after reinstall"; exit 1; }
sh "$HOME/.local/share/rex-mission-control/uninstall.sh" >/dev/null
echo PASS
