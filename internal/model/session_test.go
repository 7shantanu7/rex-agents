package model

import (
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

func TestFromRecordsIgnoresChildRecords(t *testing.T) {
	child := rec("blocked", "question", "claude-code")
	child.ID = "worker/1"
	if _, _, _, _, ok := FromRecords([]rexcli.StatusRecord{child}, "claude.exe"); ok {
		t.Fatal("child record used as the session state")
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
