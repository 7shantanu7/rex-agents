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

func TestPlainPathStripsFileURL(t *testing.T) {
	if got := plainPath("file://localhost/Users/shantanu"); got != "/Users/shantanu" {
		t.Fatalf("got %q", got)
	}
	if got := plainPath("/Users/shantanu"); got != "/Users/shantanu" {
		t.Fatalf("got %q", got)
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

// A multi-line argument (the snapshot script) is not repeated in errors.
func TestExecRunnerErrorLeavesOutScripts(t *testing.T) {
	_, err := ExecRunner{Bin: "/bin/sh"}.Run(context.Background(), "-c", "echo boom >&2; exit 3\n# the rest of a long script")
	if err == nil || strings.Contains(err.Error(), "long script") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err %v", err)
	}
}

func TestSnapshotParsesLuaOutput(t *testing.T) {
	f := &FakeRunner{Handler: func(args []string) ([]byte, error, bool) {
		if len(args) > 2 && args[2] == "do" {
			return fixture(t, "snapshot_linux.json"), nil, true
		}
		return nil, nil, false
	}}
	got, err := (Client{R: f, Host: "Oracle_Server"}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "session:R" || len(got[0].Blocks) != 2 || len(got[1].Blocks) != 0 {
		t.Fatalf("got %+v", got)
	}
	b := got[0].Blocks[0]
	if b.Block.ID != "block:R1" || b.Block.WindowID != "window:RW" || len(b.Records) != 1 || b.Records[0].State != "working" ||
		b.Title != "Virtual machine definition" || b.Pwd != "/home/ubuntu/api" || b.FgCwd != "/home/ubuntu/api" {
		t.Fatalf("block %+v", b)
	}
	// On Linux the claude process names itself after its version.
	if b.FgName != "claude" {
		t.Fatalf("foreground name %q", b.FgName)
	}
	if len(got[0].Blocks[1].Records) != 0 {
		t.Fatalf("empty records {} not empty: %+v", got[0].Blocks[1])
	}
}

func TestParseSnapshotReportsScriptError(t *testing.T) {
	if _, err := ParseSnapshot([]byte(`{"error":"stream is not attached"}`)); err == nil || !strings.Contains(err.Error(), "not attached") {
		t.Fatalf("err %v", err)
	}
	if _, err := ParseSnapshot([]byte(`listening: 7 handlers, every session; Ctrl-C to stop`)); err == nil {
		t.Fatal("a status line parsed as a snapshot")
	}
}

func TestFeedArgsRunOneScriptForEverySession(t *testing.T) {
	a := FeedArgs("Oracle_Server")
	if len(a) != 6 || a[0] != "-S" || a[1] != "Oracle_Server" || a[2] != "do" || a[3] != "-e" || a[5] != "--all" {
		t.Fatalf("args %q", a[:min(len(a), 3)])
	}
	if !strings.Contains(a[4], "rex.on(") || !strings.Contains(a[4], "local function snapshot()") || !strings.Contains(a[4], "local REFRESH_SECONDS = 30") {
		t.Fatal("feed script missing its parts")
	}
	if l := FeedArgs(""); l[0] != "do" {
		t.Fatalf("local args %q", l[0])
	}
	custom := FeedArgsEvery("", 12)
	if !strings.Contains(custom[2], "local REFRESH_SECONDS = 12") {
		t.Fatalf("custom refresh not embedded: %q", custom[2][:min(len(custom[2]), 60)])
	}
}
