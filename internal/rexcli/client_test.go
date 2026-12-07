package rexcli

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const blk = "block:01a24db4-f12f-76b2-ba65-34defaa5b501"
const sess = "session:01a24db4-f12f-7334-bc88-f1a958cfd62f"

func local(f *FakeRunner) Client { return Client{R: f} }

func TestSessions(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"session ls --json": fixture(t, "session_ls.json")}}
	got, err := local(f).Sessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != sess || got[0].Label != "rex-recommended-settings" {
		t.Fatalf("got %+v", got)
	}
}

func TestBlocks(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"block ls -s " + sess + " --json": fixture(t, "block_ls.json")}}
	got, err := local(f).Blocks(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].ID != blk || got[0].WindowID == "" || !strings.HasPrefix(got[0].Flavor, "com.superlogical.terminal") {
		t.Fatalf("got %+v", got)
	}
}

func TestTitleReturnsOwner(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"block call -b " + blk + " title": fixture(t, "title.json")}}
	title, owner, err := local(f).Title(context.Background(), blk)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Rex recommended settings" || owner != "claude.exe" {
		t.Fatalf("got %q %q", title, owner)
	}
}

func TestPwdStripsFileURL(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"block call -b " + blk + " pwd": fixture(t, "pwd.json")}}
	got, err := local(f).Pwd(context.Background(), blk)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/Users/shantanu" {
		t.Fatalf("got %q", got)
	}
}

func TestProgramStatus(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"block call -b " + blk + " program_status": fixture(t, "program_status.json")}}
	got, err := local(f).ProgramStatus(context.Background(), blk)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	r := got[0]
	if r.State != "working" || r.App != "claude-code" || r.EffectiveApp != "claude-code" || r.OwnerName != "claude.exe" || r.OwnerPID != 28140 || r.UpdatedAt.IsZero() || r.Msg == "" {
		t.Fatalf("got %+v", r)
	}
}

func TestClients(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"client ls --json": fixture(t, "client_ls.json")}}
	got, err := local(f).Clients(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var app *ClientInfo
	for i := range got {
		if got[i].Kind == "app" {
			app = &got[i]
		}
	}
	if app == nil || app.ID != "client:01a24db7-2a18-7372-8bb9-1c7ee884af4f" || len(app.SessionIDs) != 1 || app.SessionIDs[0] != sess {
		t.Fatalf("got %+v", got)
	}
}

func TestCapture(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"block capture -b " + blk: []byte("hello\n")}}
	got, err := local(f).Capture(context.Background(), blk)
	if err != nil || got != "hello\n" {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestFocusAndSelectArgs(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{}}
	c := Client{R: f, Host: "Oracle_Server"}
	if err := c.SelectInApp(context.Background(), "client:X", "session:S", "window:W"); err != nil {
		t.Fatal(err)
	}
	if err := c.Focus(context.Background(), "block:B"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"-S", "Oracle_Server", "-C", "client:X", "do", "session.select", "session_id=session:S", "window_id=window:W"},
		{"-S", "Oracle_Server", "block", "focus", "block:B"},
	}
	if !reflect.DeepEqual(f.Calls, want) {
		t.Fatalf("calls %v", f.Calls)
	}
}

func TestRemoteClientPrefixesServer(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"-S Oracle_Server session ls --json": fixture(t, "session_ls.json")}}
	if _, err := (Client{R: f, Host: "Oracle_Server"}).Sessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.Calls[0][0] != "-S" || f.Calls[0][1] != "Oracle_Server" {
		t.Fatalf("calls %v", f.Calls)
	}
}

func TestHostsParsesTable(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"hosts": fixture(t, "hosts.txt")}}
	got, err := Hosts(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"Oracle_Server"}) {
		t.Fatalf("got %v", got)
	}
}

func TestFakeRunnerUnknownCallErrors(t *testing.T) {
	f := &FakeRunner{}
	if _, err := local(f).Sessions(context.Background()); err == nil {
		t.Fatal("want error for unrecorded call")
	}
}

func TestForeground(t *testing.T) {
	f := &FakeRunner{Responses: map[string][]byte{"block call -b " + blk + " process": fixture(t, "process.json")}}
	got, cwd, err := local(f).Foreground(context.Background(), blk)
	if err != nil || got != "claude.exe" || cwd != "/Users/shantanu" {
		t.Fatalf("got %q %q %v", got, cwd, err)
	}
}
