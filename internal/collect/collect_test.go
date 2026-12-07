package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

const (
	sess   = "session:S"
	claude = "block:C"
	shell  = "block:Z"
)

func hostFake() *rexcli.FakeRunner {
	f := &rexcli.FakeRunner{Responses: map[string][]byte{
		"session ls --json": []byte(`{"sessions":[{"session_id":"session:S","label":"work"}]}`),
		"block ls -s session:S --json": []byte(`{"blocks":[
			{"block_id":"block:C","window_id":"window:W","flavor":"com.superlogical.terminal.shell"},
			{"block_id":"block:Z","window_id":"window:W","flavor":"com.superlogical.terminal.shell"},
			{"block_id":"block:F","window_id":"window:W","flavor":"com.superlogical.fs.fs"}]}`),
		"block call -b block:C program_status": []byte(`{"records":[{"state":"done","app":"claude-code","effective_app":"claude-code","msg":"Finished","updated_at":"2026-12-06T16:53:46-08:00","owner":{"pid":1,"name":"claude.exe"}}]}`),
		"block call -b block:C title":          []byte(`{"title":"Rex recommended settings","owner":{"pid":1,"name":"claude.exe"}}`),
		"block call -b block:C pwd":            []byte(`{"pwd":"file://mac.local/srv/nowhere/mission"}`),
		"block call -b block:C process":        []byte(`{"foreground":{"pid":1,"name":"claude.exe"}}`),
		"block call -b block:Z process":        []byte(`{"foreground":{"pid":2,"name":"zsh"}}`),
		"block call -b block:Z program_status": []byte(`{"records":[]}`),
		"block call -b block:Z title":          []byte(`{"title":"zsh","owner":{"pid":2,"name":"zsh"}}`),
		"block call -b block:Z pwd":            []byte(`{"pwd":"file://mac.local/tmp"}`),
	}}
	f.Handler = func(args []string) ([]byte, error, bool) { return snapshotFrom(f, args) }
	return f
}

// snapshotFrom answers the one-call host snapshot (rex do -e SCRIPT --json)
// from the per-call responses, so each test can still describe one pane's
// answers on its own. A missing per-call answer is left out, as the script does.
func snapshotFrom(f *rexcli.FakeRunner, args []string) ([]byte, error, bool) {
	prefix := ""
	if len(args) > 2 && args[0] == "-S" {
		prefix, args = "-S "+args[1]+" ", args[2:]
	}
	if len(args) == 0 || args[0] != "do" {
		return nil, nil, false
	}
	get := func(k string) json.RawMessage { return f.Responses[prefix+k] }
	var sl struct {
		Sessions []struct {
			ID string `json:"session_id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(get("session ls --json"), &sl); err != nil {
		return nil, fmt.Errorf("fake snapshot: %w", err), true
	}
	type blk map[string]any
	var out struct {
		Sessions []map[string]any `json:"sessions"`
	}
	for _, s := range sl.Sessions {
		var bl struct {
			Blocks []rexcli.BlockInfo `json:"blocks"`
		}
		json.Unmarshal(get("block ls -s "+s.ID+" --json"), &bl)
		blocks := []blk{}
		for _, b := range bl.Blocks {
			if !strings.HasPrefix(b.Flavor, "com.superlogical.terminal") {
				continue
			}
			e := blk{"block_id": b.ID, "window_id": b.WindowID, "flavor": b.Flavor}
			for _, m := range []string{"program_status", "process", "title", "pwd"} {
				if r := get("block call -b " + b.ID + " " + m); r != nil {
					e[m] = r
				}
			}
			blocks = append(blocks, e)
		}
		out.Sessions = append(out.Sessions, map[string]any{"session_id": s.ID, "blocks": blocks})
	}
	b, err := json.Marshal(out)
	return b, err, true
}

// One collect of a host is one rex call (one SSH connection for a remote
// host), however many panes it has.
func TestCollectHostMakesOneRexCall(t *testing.T) {
	f := hostFake()
	got, err := CollectHost(context.Background(), rexcli.Client{R: f})
	if err != nil || len(got) != 1 || len(f.Calls) != 1 {
		t.Fatalf("%d rex calls: %v", len(f.Calls), f.Calls)
	}
}

func TestCollectHostOneClaudeOneShell(t *testing.T) {
	got, err := CollectHost(context.Background(), rexcli.Client{R: hostFake()})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 session, got %+v", got)
	}
	s := got[0]
	if s.SessionID != sess || s.WindowID != "window:W" || s.BlockID != claude || s.State != model.Done ||
		s.Topic != "Rex recommended settings" || s.Project != "mission" || s.Dir != "/srv/nowhere/mission" || s.Msg != "Finished" || s.Host != "" {
		t.Fatalf("got %+v", s)
	}
}

func TestCollectHostSkipsNonTerminalBlocks(t *testing.T) {
	f := hostFake()
	CollectHost(context.Background(), rexcli.Client{R: f})
	for _, c := range f.Calls {
		for _, a := range c {
			if a == "block:F" {
				t.Fatalf("called a non-terminal block: %v", c)
			}
		}
	}
}

// The title's owner is whoever last set it, not who runs now: a stale
// "claude.exe" title owner must not keep a dead session's working state.
func TestCollectHostUsesLiveForegroundNotTitleOwner(t *testing.T) {
	f := hostFake()
	f.Responses["block call -b block:C program_status"] = []byte(`{"records":[{"state":"working","app":"claude-code","effective_app":"claude-code","updated_at":"2026-12-06T16:53:46-08:00"}]}`)
	f.Responses["block call -b block:C process"] = []byte(`{"foreground":{"pid":9,"name":"zsh"}}`)
	got, _ := CollectHost(context.Background(), rexcli.Client{R: f})
	if len(got) != 0 {
		t.Fatalf("stale working session shown: %+v", got)
	}
}

func TestCollectHostTitleFailureKeepsLiveSession(t *testing.T) {
	f := hostFake()
	f.Responses["block call -b block:C program_status"] = []byte(`{"records":[{"state":"working","app":"claude-code","effective_app":"claude-code","updated_at":"2026-12-06T16:53:46-08:00"}]}`)
	delete(f.Responses, "block call -b block:C title")
	got, _ := CollectHost(context.Background(), rexcli.Client{R: f})
	if len(got) != 1 || got[0].State.Label() != "working" {
		t.Fatalf("live session hidden when title fails: %+v", got)
	}
}

func TestCollectOneReturnsAllSessionIDs(t *testing.T) {
	f := hostFake()
	f.Responses["session ls --json"] = []byte(`{"sessions":[{"session_id":"session:S"},{"session_id":"session:EMPTY"}]}`)
	f.Responses["block ls -s session:EMPTY --json"] = []byte(`{"blocks":[]}`)
	r := CollectOne(context.Background(), f, "", time.Second)
	if r.Err != nil || len(r.SessionIDs) != 2 || r.SessionIDs[0] != "session:EMPTY" || r.SessionIDs[1] != "session:S" {
		t.Fatalf("got %+v", r)
	}
}

// A pane that runs claude directly (not from a shell) reports no folder of its
// own; the folder comes from the claude process instead.
func TestCollectHostFallsBackToProcessFolder(t *testing.T) {
	f := hostFake()
	f.Responses["block call -b block:C pwd"] = []byte(`{}`)
	f.Responses["block call -b block:C process"] = []byte(`{"foreground":{"pid":1,"name":"claude.exe","cwd":"/srv/nowhere/api"}}`)
	got, err := CollectHost(context.Background(), rexcli.Client{R: f})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v %v", got, err)
	}
	if got[0].Dir != "/srv/nowhere/api" || got[0].Project != "api" {
		t.Fatalf("got dir %q project %q", got[0].Dir, got[0].Project)
	}
}

func TestFromSnapshotMatchesCollectHost(t *testing.T) {
	f := hostFake()
	want, _ := CollectHost(context.Background(), rexcli.Client{R: f})
	out, _, _ := snapshotFrom(f, []string{"do"})
	snap, err := rexcli.ParseSnapshot(out)
	if err != nil {
		t.Fatal(err)
	}
	r := FromSnapshot("", snap)
	if r.Err != nil || len(r.Sessions) != len(want) || r.Sessions[0] != want[0] || len(r.SessionIDs) != 1 {
		t.Fatalf("got %+v want %+v", r, want)
	}
}

// A program can set any title: escape codes and control characters in it
// must not reach the list, where they would move the cursor or recolor it.
func TestTitleIsCleaned(t *testing.T) {
	f := hostFake()
	f.Responses["block call -b block:C title"] = []byte(`{"title":"\u001b[31mred\u001b[0m\ttab\u0007 ok "}`)
	got, _ := CollectHost(context.Background(), rexcli.Client{R: f})
	if len(got) != 1 || got[0].Topic != "red tab ok" {
		t.Fatalf("topic %q", got[0].Topic)
	}
}

func TestFromSnapshotListsEveryPane(t *testing.T) {
	f := hostFake()
	out, _, _ := snapshotFrom(f, []string{"do"})
	snap, _ := rexcli.ParseSnapshot(out)
	r := FromSnapshot("", snap)
	if len(r.Panes) != 2 || !r.HasPane("block:Z") || !r.HasPane("block:C") || r.HasPane("block:F") {
		t.Fatalf("panes %v", r.Panes)
	}
}
