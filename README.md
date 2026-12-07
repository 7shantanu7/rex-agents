# rex-agents

Every Claude Code session you run in [Rex](https://www.superlogical.com/rex), on every machine Rex is connected to, in one list. It shows which sessions need you, which are done, and which are still working. Press Enter or click a line and the Rex app takes you there.

![mission in Rex: four Claude Code sessions doing real work, with the live agents list docked on the right](assets/demo.gif)

Full-quality video: [assets/demo.mp4](assets/demo.mp4). Website: https://7shantanu7.github.io/rex-agents/

## What it does

- **Every server, one list.** Sessions on your Mac and on every host in `rex hosts` show up together. Remote sessions carry their host, like `@Oracle_Server`.
- **Jump across servers.** Press Enter, a number key, or click a line, and Rex switches to that session on its own server and focuses its pane. `mission next` takes you to the next session waiting for you, whichever server it's on.
- **See why it's waiting.** ▲ needs you blinks, and each waiting session shows the question, permission, or login it's waiting on.
- **Peek without switching.** `p` in the list shows the end of any session's screen, local or remote. `mission show NAME` prints it in your shell.
- **Lists that manage themselves.** `mission dock` splits a narrow list column beside the top-right pane of every tab that has none; `mission dock --toggle` and `mission undock` take them away. A list closed with Cmd+W exits instead of running on unseen.
- **Light.** One SSH connection per host, whatever the number of lists or panes. All open lists share one feed: about 5 MB per list and 0.25% of one CPU core. A host that drops shows as offline and reconnects on its own.
- **Yours to tune.** Colors, title, compact mode, and which hosts to show, in one settings file (`mission config init`).

## Install

You need Rex, Claude Code, and Go 1.26 or newer.

```sh
git clone https://github.com/7shantanu7/rex-agents.git && cd rex-agents && sh install.sh
```

The installer puts `mission` in `~/.local/bin`, copies the Rex shortcut to `~/.local/share/rex-mission-control`, and adds one line to your Rex `init.lua`. If `init.lua` already exists it keeps a copy at `init.lua.mission-backup`. Then it reloads the Rex config. Nothing is sent anywhere except your own Rex servers.

Then run `mission doctor`.

## Use

| Command | What it does |
| --- | --- |
| `mission` | Print every session: host, state, age, project, topic (plus reason for waiting/error and active subagent count). |
| `mission --json` | The same as JSON, plus hosts that didn't answer. |
| `mission watch` | A live list. Arrow keys, j/k, or scroll wheel move; Enter, 1–9, or a click jump; `n` jumps to the next waiting session; `/` filters; `p` or Space peeks at the selected screen; `i`/`c`/`a` toggle idle, compact, and attention-only; `r` refreshes and reloads settings; `q` quits. |
| `mission go NAME` | Jump to a session. NAME is part of its topic or project, or its id. If it matches more than one, mission lists them and does nothing. |
| `mission next` | Jump directly to the oldest session that needs you (or finished, or errored). |
| `mission show NAME` | Print the end of a session's screen. |
| `mission dock [--toggle]` | Open the live list as a narrow column on the right side of the top-right pane, in every tab that has none (`--toggle` closes existing lists instead). |
| `mission undock` | Close those lists. |
| `mission doctor` | Check Rex, each host, the Rex app, Remote Control, and say what to fix. |
| `mission config` | Show the settings in use and where the file is. |
| `mission config init` | Write a settings file with every option and its default, to edit. |
| `mission version` | Print the version. |

Cmd+Shift+M opens the picker anywhere in Rex, as a narrow column beside the current pane. The command palette also includes "Mission: Pick Session", "Mission: Jump to Next Waiting Session", "Mission: Open List in Every Tab", "Mission: Close List in Every Tab", and "Mission: Toggle List in Every Tab". To change keys, put `MISSION_KEY = "cmd+shift+j"` (or `false` for no key) or `MISSION_NEXT_KEY = "cmd+shift+n"` in `init.lua` above the rex-mission-control line.

<img src="assets/list.png" width="310" alt="The agents list: one session asking a question, two done, three working">

| Mark | State | Meaning |
| --- | --- | --- |
| ▲ | needs you | Waiting for a permission, an answer, or a login. |
| ✔ | done | Finished a turn you haven't looked at yet. |
| ● | working | Running. |
| ○ | idle | At rest. |
| ✖ | error | Stopped with an error. |

### Settings

Run `mission config init` to write `~/.config/rex-mission-control/config.toml` (or under `$XDG_CONFIG_HOME`). Every option is in it with its default, so change what you want and delete the rest. Press `r` in the list to apply changes; `[dock]` changes apply at the next `mission dock`.

| Setting | Default | What it does |
| --- | --- | --- |
| `list.title` | `"agents"` | The name at the top of the list. `""` shows only the counts. |
| `list.blink` | `true` | Blink the ▲ of sessions that need you. |
| `list.blink_ms` | `600` | How long each blink phase lasts. |
| `list.show_age` | `true` | Show how long each session has been in its state. |
| `list.show_project` | `true` | Show the project under each topic. |
| `list.show_idle` | `true` | List sessions that are at rest. |
| `list.compact` | `false` | One line per session, no gaps. |
| `list.esc_quits` | `false` | Let Esc close the docked list. q and Ctrl+C always do; Esc always closes the picker. |
| `list.refresh_seconds` | `30` | How often to re-read everything as a safety net. |
| `dock.width` | `0.2` | The docked list's share of the window. |
| `dock.max_share` | `0.5` | The most of the split pane the list may take. |
| `hosts.include_remote` | `true` | List sessions on the hosts in `rex hosts`. |
| `hosts.skip` | `[]` | Host labels to leave out. |
| `colors.*` | | `needs_you`, `done`, `working`, `idle`, `error`, `accent`, `dim`, `text`: a 256-color number or `#rrggbb`. |

A setting mission can't use (a typo, a value out of range) is named in the error, and the list keeps the settings it had. The picker key lives in your Rex `init.lua` (see above).

### Alerts

Put an executable file at `~/.config/rex-mission-control/alert` (or under `$XDG_CONFIG_HOME`). `mission watch` runs it once each time a session becomes done or needs you, even with lists in several tabs, with the host, the state, and the topic as arguments, plus environment variables `MISSION_HOST`, `MISSION_STATE`, `MISSION_TOPIC`, `MISSION_PROJECT`, `MISSION_DIR`, `MISSION_BLOCK_ID`, `MISSION_SESSION_ID`, `MISSION_KIND`, and `MISSION_MSG`. For example, a sound (or click-to-jump notification via `terminal-notifier -execute "mission go $MISSION_BLOCK_ID"`):

```sh
#!/bin/sh
afplay /System/Library/Sounds/Glass.aiff
```

### Remote Control

Jumping uses Rex client actions, which need Remote Control turned on in the Rex app (Settings > Remote Control). It is off by default. mission never turns it on; `mission doctor` tells you when it's off.

## How it works

- **Sessions.** For each server, mission runs one small Lua script (`rex [-S HOST] do -e`) that lists the Rex sessions and their terminal panes and reads each pane's Program Status records. A remote host costs one SSH connection per refresh, however many panes it has. A pane is a Claude Code session when its root record comes from `claude-code`. Claude Code reports these itself.
- **States.** The record's state maps to the list (blocked becomes "needs you"). A `working` or `blocked` record from a pane where Claude is no longer the foreground process is stale and hidden; `done` and `error` stay until cleared, as the protocol says.
- **Topic and project.** The topic is the pane title, which Claude Code sets. The project is the git repository of the pane's folder (on remote hosts, the folder name).
- **Live updates.** `mission watch` runs a small Lua feed (`rex [-S HOST] do -e … --all`) on each server, one persistent stream per host, that debounces Rex events, prints a snapshot line only when something changed, and re-reads on a timer (`list.refresh_seconds`, default 30s) as a safety net. A host that drops shows as offline and reconnects with backoff. Open lists share one set of feeds over a local Unix socket: the first list leads and runs the feeds (and alerts), later lists follow, and a follower takes over if the leader closes.
- **Closed panes.** Closing a pane in the Rex app (Cmd+W) leaves its program running, so Rex can undo the close. A list notices that its pane is gone and exits.
- **Jumping.** The Rex app is a separate client on each server it's connected to. mission asks the app's client on the session's own server to show the session, then focuses the pane. If "focus follows mouse" is on in Rex, the pane under the pointer takes focus back when the tab changes.

## Resources

mission is built to stay out of the way. Measured on a Mac with four docked lists, one remote host, and six Claude sessions:

| | Memory | Processes |
| --- | --- | --- |
| Leading list | about 6 MB | its own, plus one `rex` per host (about 19 MB each) |
| Every other list, and the picker | about 5 MB | none |
| Total for four lists and two hosts | about 60 MB | 6 |

CPU: about 0.25% of one core per list, and almost none for the feeds, measured while sessions were working. A list redraws at most 20 times a second, and at rest only every 30 seconds to update ages. A remote host costs one SSH connection, whatever the number of lists or panes.

## Remove

```sh
sh ~/.local/share/rex-mission-control/uninstall.sh
```

This puts `init.lua` back exactly as it was.

## Build

```sh
go build -o mission ./cmd/mission
```

`mission version` prints the version, or the commit a build came from.

Tested with Rex 1.0.2-preview.1 and Claude Code 2.1 on macOS.

## License

MIT.
