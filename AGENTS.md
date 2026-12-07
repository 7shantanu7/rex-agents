# AGENTS.md

Guide for coding agents (Claude Code, etc.) working on `rex-mission-control`.

## What this repo is

`mission` is a single-binary Go CLI/TUI that lists every Claude Code session running in [Rex](https://rex.superlogical.com) across the local server and every remote host in `rex hosts`, shows live state (`needs you`, `done`, `working`, `idle`, `error`), and jumps to a session through Rex client actions.

## Build, test, and install

Requires Go 1.26+.

```sh
go test ./...
go test -race ./...
sh scripts/install_test.sh
go build -o bin/mission ./cmd/mission
```

All Go unit tests are hermetic and must pass without `rex` installed on `PATH` (use `rexcli.FakeRunner` and `os.Args[0]` where an executable path is checked).

## Architecture

- `cmd/mission/` — CLI entry point (`main.go`) and position-independent flag parser (`args.go`). Wires `config`, `collect`, `live`, `hub`, `ui`, `jump`, `dock`, `doctor`, and `match`.
- `internal/rexcli/` — Wrapper around the `rex` CLI via the `Runner` interface (`ExecRunner` in prod, `FakeRunner` in tests). Embeds Lua scripts via `//go:embed`:
  - `snapshot.lua` + `snapshot_once.lua`: one-shot read of all sessions/panes on a server in one `rex do` call (one SSH round-trip per remote host).
  - `snapshot.lua` + `feed.lua`: long-running `rex do -e … --all` stream that listens to Rex events, debounces 150ms, emits JSON lines only when changed, and re-reads every `REFRESH_SECONDS` as a safety net.
  - `resolve.go`: locates `rex` via `$REX_BIN`, `PATH`, or the macOS Rex Server app bundle (important when Rex's Lua shortcut invokes `mission` with a minimal environment).
- `internal/model/` — `Session`, `State`, `FromRecords` (maps `claude-code` Program Status Protocol records; blocked/errored child subagents escalate over working/idle roots; stale working/blocked records without a Claude foreground process are hidden), `Subagents` (counts active child subagents), and `ProjectName`.
- `internal/collect/` — Turns snapshots into `HostResult`s (`FromSnapshot`), runs parallel per-host timeouts (`CollectAll`, `CollectOne`), sorts sessions, and strips ANSI/control chars from pane titles.
- `internal/live/` — Per-host reconnecting `Feed` with exponential backoff, multi-host `Lead` manager (re-reads `rex hosts` periodically and on `RecheckNow`, starts newly kept hosts, stops newly skipped hosts), and thread-safe `Alerter` (`Observe` / `ObserveHost`, passing positional args plus `MISSION_*` env vars).
- `internal/hub/` — Local Unix domain socket (`/tmp/rex-mission-control-<uid>.sock` via `os.TempDir()`) so multiple docked/picker `mission watch` panes share one set of `rex` feeds. First process leads; followers stream updates over the socket and can send `"refresh\n"` to poke the leader; a follower takes over on leader exit.
- `internal/ui/` — Bubble Tea TUI (`app.go`: live list, `/` incremental filter, `p`/`Space` inline screen peek, mouse wheel scroll, `i`/`c`/`a` view toggles, `n` next-waiting jump), card/header renderer (`list.go`: renders `Kind`/`Msg` on blocked/error cards and `+N` subagent counts), and table/JSON renderers (`table.go`).
- `internal/jump/` — Finds the Rex app client on the session's own server, sends `session.select`, and retries `block focus` (`focusSettled`) until Rex finishes settling focus.
- `internal/dock/` — Splits/closes/toggles (`Dock`, `Undock`, `Toggle`) `label = "mission"` columns on the top-right tiled pane of every tab, resizing after `new_split` to counter Rex's autobalance.
- `internal/match/` — Unambiguous session lookup (`Find`: exact/suffix ID → topic substring → project substring; never guesses on ties) and `Next` (oldest waiting: `Blocked` → `Done` → `Error`).
- `internal/doctor/` — Setup diagnostics (`rex`, local server, remote hosts, Rex app, Remote Control, active sessions).
- `internal/config/` — TOML config (`$XDG_CONFIG_HOME/rex-mission-control/config.toml` or `~/.config/...`), strict unknown-key and range validation, `AlertPath()`, and embedded `template.toml`.
- `rex/mission.lua`, `install.sh`, `uninstall.sh` — Rex keybindings (`MISSION_KEY` default `Cmd+Shift+M`, optional `MISSION_NEXT_KEY`) + command palette actions (`mission_pick`, `mission_next`, `mission_dock`, `mission_undock`, `mission_toggle_dock`) and reversible installer (preserves symlinks and trailing newlines in `init.lua`).

## Key invariants & Rex quirks

- **Single connection per remote host:** Never go back to per-block `rex block call` loops; keep remote reads inside `snapshot.lua` / `feed.lua`.
- **Lua empty tables:** Lua serializes empty arrays as `{}`. Use `jsonList[T]` in `internal/rexcli/snapshot.go` for any list coming from Lua JSON.
- **Linux Claude process name:** On Linux, Claude Code may set its process name to its version string; `owner.program()` in `internal/rexcli/types.go` checks `invoked_path` and `argv0` as fallbacks.
- **Single-fire alerts across docked panes:** Alerts are attached to `live.Lead` (`LeadOptions.AlertPath`) so only the hub leader invokes the alert hook, avoiding N× duplicate alerts when docked in N tabs. `ui.App` only constructs an `Alerter` if `AppConfig.AlertPath` is explicitly set (left empty by `cmd/mission`).
- **Orphaned pane self-exit:** Closing a pane in Rex can leave its child process alive for undo. `ui.App` watches local `HostResult.Panes` against `REX_BLOCK` (`OwnPane`) and exits when its pane vanishes. Note that manual `refreshMsg` updates do not populate `Panes` and must not trigger `OwnPane` exit.
- **Test commands in Bubble Tea:** Never blindly invoke `a.next()()` inside tests without a non-blocking `a.results` channel (e.g. `closedSource` + `a.Init()`), or `<-a.results` will block forever.

## Recent changes

- **Fixed hanging UI test & non-portable doctor tests:** `TestListExitsWhenItsPaneIsGone` in `internal/ui/app_test.go` now initializes `App` with `closedSource` and checks `tea.Quit` identity before invoking batch commands; `internal/doctor/doctor_test.go` uses `os.Args[0]` instead of requiring `rex` on `PATH`.
- **Deduplicated alerts & respected `$XDG_CONFIG_HOME`:** Added `config.AlertPath()` and `Alerter.ObserveHost`, moved alert execution to `live.Lead` (`LeadOptions.AlertPath`) so only the hub leader alerts, and made `App.alerter` opt-in when `AppConfig.AlertPath != ""`.
- **Wired `list.refresh_seconds`:** Added `rexcli.FeedArgsEvery` and `REFRESH_SECONDS` in `internal/rexcli/feed.lua`, passed via `live.ExecStreamer{RefreshSeconds: ...}`.
- **Fixed `r` reload & refresh:**
  - `blinkMsg` in `internal/ui/app.go` now checks `a.cfg.Settings.List.Blink` so disabling blink stops an active blink timer immediately.
  - Pressing `r` runs an async `collect.CollectAll` refresh (`refreshMsg`) and pokes the hub leader via `hub.Connect` (`"refresh\n"` over follower sockets) → `LeadOptions.RecheckNow`, which reloads `config.toml`, starts newly kept hosts, and cancels newly skipped host feeds.
- **Consistent host filtering & colors:** `mission go` / `mission show` now pass `settings.KeepHost` to `collect.CollectAll`; `topicHi` in `internal/ui/list.go` uses `lipgloss.AdaptiveColor{Light: "235", Dark: "252"}` by default and honors custom `colors.text` with bolding.
- **Removed dead code & synced docs:** Removed unused pre-snapshot `rexcli.Client` methods (`Blocks`, `Title`, `Pwd`, `ProgramStatus`, `Foreground`) and their unused fixtures, and updated `README.md` to document the Lua feed + Unix socket hub.
- **UX & scaling pass (Sections 1 & 2):**
  - Rendered `Kind`/`Msg` detail on `Blocked`/`Error` cards (`internal/ui/list.go`) and in `RenderTable` (`internal/ui/table.go`), plus active child subagent counts (`+N`, via `model.Subagents`).
  - Added `match.Next` + `mission next` CLI subcommand + `n` shortcut in `watch` + `mission_next` Rex action (with optional `MISSION_NEXT_KEY`).
  - Added `dock.Toggle` + `mission dock --toggle` + `mission_undock` and `mission_toggle_dock` Rex actions in `rex/mission.lua`.
  - Passed `MISSION_HOST`, `MISSION_STATE`, `MISSION_TOPIC`, `MISSION_PROJECT`, `MISSION_DIR`, `MISSION_BLOCK_ID`, `MISSION_SESSION_ID`, `MISSION_KIND`, and `MISSION_MSG` env vars to the alert hook (`internal/live/alert.go`).
  - Added `/` incremental filtering, `p`/`Space` inline screen peek (via `Client.Capture` + bottom drawer), mouse wheel scrolling, and instant `i`/`c`/`a` (idle/compact/attention-only) toggles in `internal/ui/app.go`.

## Planned / open areas

- See `docs/future/other-terminals.md` for parked design notes on adding non-Rex backends (`herdr`, `cmux`, `tmux`).
- Multi-agent Program Status support (making the `"claude-code"` app filter configurable in `config.toml` for Codex/OpenCode/etc.).
- Remote git root resolution inside `snapshot.lua`, hot-restarting feeds when `list.refresh_seconds` changes on `r`, and `$XDG_RUNTIME_DIR` socket path hardening on Linux.
