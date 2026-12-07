package collect

import (
	"context"
	"testing"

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
