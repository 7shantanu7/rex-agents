package jump

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

const oneApp = `{"clients":[{"client_id":"client:APP","info":{"kind":"app","label":"Mac"},"session_ids":["session:S"]},{"client_id":"client:CLI","info":{"kind":"cli"}}]}`

var local = model.Session{SessionID: "session:S", WindowID: "window:W", BlockID: "block:B"}

func TestGoCallsSelectThenFocus(t *testing.T) {
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"client ls --json": []byte(oneApp)}}
	if err := Go(context.Background(), f, local, ""); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"client", "ls", "--json"},
		{"-C", "client:APP", "do", "session.select", "session_id=session:S", "window_id=window:W"},
		{"block", "focus", "block:B"},
	}
	if len(f.Calls) < 3 || !reflect.DeepEqual(f.Calls[:3], want) {
		t.Fatalf("calls %v", f.Calls)
	}
}

func TestGoRemoteUsesThatServersClient(t *testing.T) {
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"-S Oracle_Server client ls --json": []byte(oneApp)}}
	s := local
	s.Host = "Oracle_Server"
	if err := Go(context.Background(), f, s, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.Calls[1]; got[0] != "-S" || got[1] != "Oracle_Server" || got[3] != "client:APP" {
		t.Fatalf("select call %v", got)
	}
}

func TestGoNoAppOnRemoteServer(t *testing.T) {
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"-S Oracle_Server client ls --json": []byte(`{"clients":[]}`)}}
	s := local
	s.Host = "Oracle_Server"
	err := Go(context.Background(), f, s, "")
	var re *RemoteJumpError
	if !errors.As(err, &re) || re.Host != "Oracle_Server" {
		t.Fatalf("got %v", err)
	}
}

func TestGoRefusesWhenSeveralClientsAndNoHint(t *testing.T) {
	two := `{"clients":[{"client_id":"client:A","info":{"kind":"app","label":"Mac"}},{"client_id":"client:B","info":{"kind":"app","label":"iPhone"}}]}`
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"client ls --json": []byte(two)}}
	t.Setenv("REX_BLOCK", "")
	err := Go(context.Background(), f, local, "")
	if !errors.Is(err, ErrSeveralApps) {
		t.Fatalf("got %v", err)
	}
	if len(f.Calls) != 1 {
		t.Fatalf("acted anyway: %v", f.Calls)
	}
}

func TestGoSeveralClientsPicksTheOneAttachedToCaller(t *testing.T) {
	two := `{"clients":[{"client_id":"client:A","info":{"kind":"app","label":"Mac"},"session_ids":["session:MINE"]},{"client_id":"client:B","info":{"kind":"app","label":"iPhone"}}]}`
	f := &rexcli.FakeRunner{Responses: map[string][]byte{
		"client ls --json": []byte(two),
		"whoami --json":    []byte(`{"session_id":"session:MINE"}`),
	}}
	t.Setenv("REX_BLOCK", "block:X")
	if err := Go(context.Background(), f, local, ""); err != nil {
		t.Fatal(err)
	}
	if f.Calls[2][1] != "client:A" {
		t.Fatalf("calls %v", f.Calls)
	}
}

func TestGoOverrideSkipsLookup(t *testing.T) {
	f := &rexcli.FakeRunner{}
	if err := Go(context.Background(), f, local, "client:Z"); err != nil {
		t.Fatal(err)
	}
	if f.Calls[0][1] != "client:Z" {
		t.Fatalf("calls %v", f.Calls)
	}
}

func TestGoExplainsRemoteControlOff(t *testing.T) {
	f := &rexcli.FakeRunner{
		Responses: map[string][]byte{"client ls --json": []byte(oneApp)},
		Errs:      map[string]error{"-C client:APP do session.select session_id=session:S window_id=window:W": errors.New("rex -C client:APP do session.select: Remote Control is off")},
	}
	err := Go(context.Background(), f, local, "")
	if err == nil || !strings.Contains(err.Error(), "Settings") {
		t.Fatalf("got %v", err)
	}
}

// The app applies session.select a moment later and resets the window's
// focus, so Go must re-focus until the pane really has focus.
func TestGoRefocusesUntilPaneHasFocus(t *testing.T) {
	inspects := 0
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"client ls --json": []byte(oneApp)}}
	f.Hook = func(_ context.Context, args []string) error {
		if strings.Join(args, " ") == "session inspect session:S --json" {
			inspects++
			focused := "block:OTHER"
			if inspects >= 2 {
				focused = "block:B"
			}
			f.Responses["session inspect session:S --json"] = []byte(`{"windows":[{"window_id":"window:W","focused_block_id":"` + focused + `"}]}`)
		}
		return nil
	}
	settle = time.Millisecond
	if err := Go(context.Background(), f, local, ""); err != nil {
		t.Fatal(err)
	}
	focuses := 0
	for _, c := range f.Calls {
		if c[0] == "block" && c[1] == "focus" {
			focuses++
		}
	}
	if focuses != 2 || inspects != 2 {
		t.Fatalf("focuses=%d inspects=%d calls=%v", focuses, inspects, f.Calls)
	}
}
