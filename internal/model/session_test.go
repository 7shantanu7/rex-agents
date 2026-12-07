package model

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rex-mission-control/internal/rexcli"
)

var t0 = time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)

func rec(state, kind, app string) rexcli.StatusRecord {
	return rexcli.StatusRecord{State: state, Kind: kind, App: app, EffectiveApp: app, Msg: "m", UpdatedAt: t0}
}

func TestFromRecordsBlockedPermission(t *testing.T) {
	st, kind, msg, since, ok := FromRecords([]rexcli.StatusRecord{rec("blocked", "permission", "claude-code")}, "claude.exe")
	if !ok || st != Blocked || kind != "permission" || msg != "m" || !since.Equal(t0) {
		t.Fatalf("got %v %q %q %v %v", st, kind, msg, since, ok)
	}
	if st.Label() != "needs you" || st.Mark() != "▲" {
		t.Fatalf("label %q mark %q", st.Label(), st.Mark())
	}
}

func TestFromRecordsIgnoresOtherApps(t *testing.T) {
	if _, _, _, _, ok := FromRecords([]rexcli.StatusRecord{rec("working", "", "cargo")}, "cargo"); ok {
		t.Fatal("cargo record counted as Claude")
	}
}

func TestFromRecordsChildAloneIsNotASession(t *testing.T) {
	child := rec("blocked", "question", "claude-code")
	child.ID = "worker/1"
	if _, _, _, _, ok := FromRecords([]rexcli.StatusRecord{child}, "claude.exe"); ok {
		t.Fatal("child record without a root counted as a session")
	}
}

// A subagent waiting on a permission while the main session works must show
// as "needs you": that is the point of the tool.
func TestFromRecordsBlockedChildWinsOverWorkingRoot(t *testing.T) {
	child := rec("blocked", "permission", "claude-code")
	child.ID = "agent/1"
	child.Msg = "subagent wants to run rm"
	st, kind, msg, _, ok := FromRecords([]rexcli.StatusRecord{rec("working", "", "claude-code"), child}, "claude.exe")
	if !ok || st != Blocked || kind != "permission" || msg != "subagent wants to run rm" {
		t.Fatalf("got %v %q %q %v", st, kind, msg, ok)
	}
}

func TestFromRecordsErrorChildWinsOverIdleRoot(t *testing.T) {
	child := rec("error", "", "claude-code")
	child.ID = "agent/2"
	st, _, _, _, ok := FromRecords([]rexcli.StatusRecord{rec("idle", "", "claude-code"), child}, "claude.exe")
	if !ok || st != Error {
		t.Fatalf("got %v %v", st, ok)
	}
}

func TestFromRecordsWorkingChildDoesNotOverrideDoneRoot(t *testing.T) {
	child := rec("working", "", "claude-code")
	child.ID = "agent/3"
	st, _, _, _, _ := FromRecords([]rexcli.StatusRecord{rec("done", "", "claude-code"), child}, "claude.exe")
	if st != Done {
		t.Fatalf("got %v", st)
	}
}

func TestFromRecordsDeadProcessWorking(t *testing.T) {
	if _, _, _, _, ok := FromRecords([]rexcli.StatusRecord{rec("working", "", "claude-code")}, "zsh"); ok {
		t.Fatal("stale working record from a dead process shown")
	}
}

func TestFromRecordsDeadProcessDone(t *testing.T) {
	st, _, _, _, ok := FromRecords([]rexcli.StatusRecord{rec("done", "", "claude-code")}, "zsh")
	if !ok || st != Done {
		t.Fatalf("got %v %v", st, ok)
	}
}

func TestStateOrderAndLabels(t *testing.T) {
	want := []struct {
		s     State
		label string
		mark  string
	}{{Blocked, "needs you", "▲"}, {Done, "done", "✔"}, {Working, "working", "●"}, {Idle, "idle", "○"}, {Error, "error", "✖"}}
	for i, w := range want {
		if int(w.s) != i || w.s.Label() != w.label || w.s.Mark() != w.mark {
			t.Fatalf("%d: %v %q %q", i, w.s, w.s.Label(), w.s.Mark())
		}
	}
}

func TestProjectNameGitRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	os.MkdirAll(sub, 0o755)
	if got := ProjectName(sub, true); got != "repo" {
		t.Fatalf("got %q", got)
	}
	if got := ProjectName("/srv/app/web", false); got != "web" {
		t.Fatalf("remote got %q", got)
	}
}

func TestStateRoundTripsThroughJSON(t *testing.T) {
	for st := Blocked; st <= Error; st++ {
		b, err := json.Marshal(Session{State: st})
		if err != nil {
			t.Fatal(err)
		}
		var back Session
		if err := json.Unmarshal(b, &back); err != nil || back.State != st {
			t.Fatalf("%v -> %s -> %v (%v)", st, b, back.State, err)
		}
	}
	var s Session
	if err := json.Unmarshal([]byte(`{"state":"sleeping"}`), &s); err == nil {
		t.Fatal("unknown state accepted")
	}
}

func TestSubagentsCountsActiveChildren(t *testing.T) {
	w1 := rec("working", "", "claude-code")
	w1.ID = "agent/1"
	b1 := rec("blocked", "permission", "claude-code")
	b1.ID = "agent/2"
	d1 := rec("done", "", "claude-code")
	d1.ID = "agent/3"
	e1 := rec("error", "", "claude-code")
	e1.ID = "agent/4"
	other := rec("working", "", "cargo")
	other.ID = "cargo/1"

	recs := []rexcli.StatusRecord{rec("working", "", "claude-code"), w1, b1, d1, e1, other}
	if got := Subagents(recs, "claude.exe"); got != 3 {
		t.Fatalf("live subagents = %d, want 3", got)
	}
	// When claude is no longer in the foreground, only error subagents remain non-stale.
	if got := Subagents(recs, "zsh"); got != 1 {
		t.Fatalf("dead-proc subagents = %d, want 1", got)
	}
}
