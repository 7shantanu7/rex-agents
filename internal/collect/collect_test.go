package collect

import (
	"context"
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
	return &rexcli.FakeRunner{Responses: map[string][]byte{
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
