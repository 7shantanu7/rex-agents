// Package model holds the Session type and how Rex status records map to it.
package model

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-mission-control/internal/rexcli"
)

// State is a session's state. The order is the display group order.
type State int

const (
	Blocked State = iota
	Done
	Working
	Idle
	Error
)

var labels = [...]string{"needs you", "done", "working", "idle", "error"}
var marks = [...]string{"▲", "✔", "●", "○", "✖"}

func (s State) Label() string { return labels[s] }
func (s State) Mark() string  { return marks[s] }
func (s State) String() string { return s.Label() }

// MarshalText makes JSON output use the label.
func (s State) MarshalText() ([]byte, error) { return []byte(s.Label()), nil }

// Session is one Claude Code session in one Rex pane. Host "" is the local server.
type Session struct {
	Host      string    `json:"host"`
	SessionID string    `json:"session_id"`
	WindowID  string    `json:"window_id"`
	BlockID   string    `json:"block_id"`
	State     State     `json:"state"`
	Kind      string    `json:"kind,omitempty"`
	Msg       string    `json:"msg,omitempty"`
	Topic     string    `json:"topic"`
	Project   string    `json:"project"`
	Dir       string    `json:"dir"`
	Since     time.Time `json:"since"`
}

// HostName is the host for display: "local" for the local server.
func (s Session) HostName() string {
	if s.Host == "" {
		return "local"
	}
	return s.Host
}

const app = "claude-code"

// IsClaude reports whether a foreground process name is Claude Code.
func IsClaude(proc string) bool {
	return proc == "claude" || proc == "claude.exe"
}

// FromRecords picks the Claude Code root record and maps it to a State.
// When the foreground process is no longer Claude, a working or blocked
// record is stale and is ignored; done and error still show, since the
// protocol keeps them after the program exits.
func FromRecords(recs []rexcli.StatusRecord, foreground string) (state State, kind, msg string, since time.Time, ok bool) {
	for _, r := range recs {
		if r.ID != "" || (r.App != app && r.EffectiveApp != app) {
			continue
		}
		switch r.State {
		case "blocked":
			state = Blocked
		case "done":
			state = Done
		case "working":
			state = Working
		case "idle":
			state = Idle
		case "error":
			state = Error
		default:
			continue
		}
		if (state == Working || state == Blocked) && !IsClaude(foreground) {
			return 0, "", "", time.Time{}, false
		}
		if state == Blocked {
			kind = r.Kind
		}
		return state, kind, r.Msg, r.UpdatedAt, true
	}
	return 0, "", "", time.Time{}, false
}

// ProjectName names the project of a directory: on the local machine the
// folder holding .git, otherwise (or outside a repo) the folder's own name.
func ProjectName(dir string, local bool) string {
	if dir == "" {
		return ""
	}
	dir = strings.TrimRight(dir, "/")
	if local {
		for d := dir; d != "/" && d != "." && d != ""; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
				return filepath.Base(d)
			}
		}
	}
	return filepath.Base(dir)
}
