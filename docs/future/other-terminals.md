# Parked: other terminals (herdr, cmux, tmux)

Status: parked on 2026-12-06. This version supports Rex only. Support for the
terminals below is planned for the next iteration. Nothing here is built.

## Why

Outside Rex, mission sees nothing: it learns about sessions from Rex's
Program Status records (`rex do -e` snapshot) and follows them with
`rex events --all`. Other terminals don't keep those records, so each one needs
its own backend. The list, the cards, the blinking and the settings stay the
same; only where sessions come from, how changes arrive, and how a jump
works change per backend.

## Suggested order

1. herdr: closest match, works in any terminal.
2. cmux: good data, but no "done" state and actions need socket access.
3. tmux: needs mission's own hooks; most work.

## herdr (checked with herdr 0.7.5, protocol 17)

- List: `herdr agent list` returns JSON with `agent`, `agent_status`,
  `terminal_title_stripped` (the topic), `cwd`, `foreground_cwd`,
  `workspace_id`, `tab_id`, `pane_id`, `focused`. Works from outside herdr
  (it answered from a Rex pane). Socket: `~/.config/herdr/herdr.sock`.
- States: `idle`, `working`, `blocked`, `done`, `unknown` map to idle,
  working, needs you, done; hide `unknown`.
- Live updates: socket API `events.subscribe`, event
  `pane.agent_status_changed`. One stream, like `rex events --all`.
  Full schema: `herdr api schema --json`. Snapshot: `herdr api snapshot`.
- Jump: `herdr agent focus <target>`. It focuses inside herdr; it probably
  doesn't raise the terminal window herdr runs in (not tested). If herdr runs
  in a Rex pane, select that Rex pane first, then focus the agent.
- Remote: `herdr --remote <ssh-target>`.
- Agents: claude, codex, opencode, amp, droid, pi (some only partly tested).
  State comes from the foreground process and terminal output.

## cmux (checked against the installed cmux)

- List: `cmux sessions list --json` works from outside cmux. Fields:
  `agent`, `agent_lifecycle` (`running`, `needsInput`, `idle`), `cwd`,
  `workspace_id`, `surface_id`, `updated_at`, `stored_pid_exists`.
- Stale entries: the list keeps ended sessions; 13 of 15 had
  `stored_pid_exists: false`. Filter on it.
- No "done": derive it from a `running` to `idle` change the user hasn't
  looked at. `title` was empty; take the topic from the transcript
  (`transcript_path`) or the surface title.
- Live updates: no event stream found; poll, or use `cmux hooks feed`.
- Jump: `cmux select-workspace` and `focus-panel`. The socket refuses
  processes started outside cmux ("only processes started inside cmux can
  connect") unless a socket password is set (`--password`,
  `CMUX_SOCKET_PASSWORD`, or Settings).
- Notifications: cmux reads OSC 9/99/777 and its own agent hooks
  (`cmux hooks setup`), not OSC 7501.

## tmux

- Claude inside tmux inside Rex mostly fails today: tmux drops unknown
  escape codes by default, so OSC 7501 probably never reaches Rex (not
  tested); Rex sees tmux, not claude, as the foreground process, so working
  and needs-you records look stale; a jump lands on the Rex pane, not the
  tmux window.
- A backend would need: Claude Code hooks (permission request, question,
  turn end) writing each session's state to a file; `tmux list-panes -a` to
  map sessions to panes; `tmux switch-client` / `select-pane` to jump.
  The hooks would also cover terminals with no API at all.

## Design notes for the next iteration

- A `Backend` interface per source: snapshot (sessions with host, state,
  topic, project, place), a change stream, and jump. Rex is the first
  implementation; `collect`, `live` and `jump` hold its current code.
- Show the source on each card's second line where it isn't Rex, like the
  `@host` tag today.
- Settings: a `[backends]` table to turn each source on or off.
- Keep one SSH connection per remote host per refresh, as Rex does now.
