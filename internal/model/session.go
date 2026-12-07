// Package model holds the Session type and how Rex status records map to it.
package model

import (
	"fmt"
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

func (s State) Label() string  { return labels[s] }
func (s State) Mark() string   { return marks[s] }
func (s State) String() string { return s.Label() }

// MarshalText makes JSON output use the label.
func (s State) MarshalText() ([]byte, error) { return []byte(s.Label()), nil }

// UnmarshalText reads a label back, so lists can pass sessions as JSON.
func (s *State) UnmarshalText(b []byte) error {
	for st := Blocked; st <= Error; st++ {
		if st.Label() == string(b) {
			*s = st
			return nil
		}
	}
	return fmt.Errorf("unknown state %q", b)
}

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
	Subagents int       `json:"subagents,omitempty"`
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

// FromRecords maps Claude Code's status records to one State. The root
// record (empty id) decides, except that a child record (a subagent) that is
// blocked or failed wins over a root that is only working or idle, because
// that subagent needs the user. When the foreground process is no longer
// Claude, a working or blocked result is stale and is ignored; done and error
// still show, since the protocol keeps them after the program exits.
func FromRecords(recs []rexcli.StatusRecord, foreground string) (state State, kind, msg string, since time.Time, ok bool) {
	var root *rexcli.StatusRecord
	var child *rexcli.StatusRecord
	childState := Idle
	for i := range recs {
		r := &recs[i]
		if r.App != app && r.EffectiveApp != app {
			continue
		}
		st, known := parseState(r.State)
		if !known {
			continue
		}
		if r.ID == "" {
			if root == nil {
				root = r
			}
			continue
		}
		if (st == Blocked || st == Error) && (child == nil || st < childState) {
			child, childState = r, st
		}
	}
	if root == nil {
		return 0, "", "", time.Time{}, false
	}
	pick := root
	state, _ = parseState(root.State)
	if child != nil && (state == Working || state == Idle) {
		pick, state = child, childState
	}
	if (state == Working || state == Blocked) && !IsClaude(foreground) {
		return 0, "", "", time.Time{}, false
	}
	if state == Blocked {
		kind = pick.Kind
	}
	return state, kind, pick.Msg, pick.UpdatedAt, true
}

// Subagents returns how many active Claude Code child subagents (non-empty id,
// state working, blocked, or error) are reported in recs.
func Subagents(recs []rexcli.StatusRecord, foreground string) int {
	live := IsClaude(foreground)
	n := 0
	for i := range recs {
		r := &recs[i]
		if r.ID == "" || (r.App != app && r.EffectiveApp != app) {
			continue
		}
		st, known := parseState(r.State)
		if !known {
			continue
		}
		switch st {
		case Working, Blocked:
			if live {
				n++
			}
		case Error:
			n++
		}
	}
	return n
}

func parseState(s string) (State, bool) {
	switch s {
	case "blocked":
		return Blocked, true
	case "done":
		return Done, true
	case "working":
		return Working, true
	case "idle":
		return Idle, true
	case "error":
		return Error, true
	}
	return 0, false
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
