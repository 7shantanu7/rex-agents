package dock

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"rex-mission-control/internal/rexcli"
)

const sess = "session:01a24db4-f12f-7334-bc88-f1a958cfd62f"

func fake(t *testing.T) *rexcli.FakeRunner {
	b, err := os.ReadFile("testdata/inspect.json")
	if err != nil {
		t.Fatal(err)
	}
	return &rexcli.FakeRunner{Responses: map[string][]byte{"session inspect " + sess + " --json": b}}
}

func splits(f *rexcli.FakeRunner) [][]string {
	var out [][]string
	for _, c := range f.Calls {
		if c[0] == "split" {
			out = append(out, c)
		}
	}
	return out
}

func apiCalls(f *rexcli.FakeRunner, method string) [][]string {
	var out [][]string
	for _, c := range f.Calls {
		if len(c) > 2 && c[0] == "api" && c[2] == method {
			out = append(out, c)
		}
	}
	return out
}

// The list floats as a small box in the top-right corner of each tab,
// leaving the panes underneath as they are.
func TestDockFloatsSmallBoxInTopRightCorner(t *testing.T) {
	f := fake(t)
	f.Hook = func(_ context.Context, args []string) error {
		if len(args) > 2 && args[0] == "api" {
			f.Responses[strings.Join(args, " ")] = []byte(`{"block_ids":["block:NEW"]}`)
		}
		return nil
	}
	n, err := Dock(context.Background(), f, sess, "/bin/mission")
	if err != nil {
		t.Fatal(err)
	}
	calls := apiCalls(f, "session.new_layer")
	if n != 1 || len(calls) != 1 {
		t.Fatalf("docked %d, calls %v", n, f.Calls)
	}
	var req struct {
		SessionID string    `json:"session_id"`
		WindowID  string    `json:"window_id"`
		Bounds    []float64 `json:"bounds"`
		Focus     bool      `json:"focus"`
		Layout    struct {
			Block struct {
				Label   string `json:"label"`
				Options struct {
					Command []string `json:"command"`
				} `json:"options"`
			} `json:"block"`
		} `json:"layout"`
	}
	if err := json.Unmarshal([]byte(calls[0][3]), &req); err != nil {
		t.Fatal(err)
	}
	b := req.Bounds
	if req.SessionID != sess || req.WindowID != "window:01a24db4-f15a-70bb-bef1-d6d4ae54a42a" || req.Focus ||
		req.Layout.Block.Label != "mission" || strings.Join(req.Layout.Block.Options.Command, " ") != "/bin/mission watch" {
		t.Fatalf("request %+v", req)
	}
	if len(b) != 4 || b[2] > 0.25 || b[3] > 0.3 || b[0]+b[2] < 0.97 || b[0]+b[2] > 1 || b[1] > 0.03 {
		t.Fatalf("bounds %v: want a small box at the top-right corner", b)
	}
	if len(apiCalls(f, "session.new_split")) != 0 || len(apiCalls(f, "session.resize_pane")) != 0 {
		t.Fatalf("dock changed the tiled layout: %v", f.Calls)
	}
}

func TestUndockClosesOnlyMissionPanes(t *testing.T) {
	f := fake(t)
	n, err := Undock(context.Background(), f, sess)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("closed %d", n)
	}
	last := f.Calls[len(f.Calls)-1]
	if strings.Join(last, " ") != "block close block:01a24e13-12ab-7791-af8d-b21cf970cb65" {
		t.Fatalf("calls %v", f.Calls)
	}
}
