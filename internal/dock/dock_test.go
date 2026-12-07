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

func apiCalls(f *rexcli.FakeRunner) [][]string {
	var out [][]string
	for _, c := range f.Calls {
		if len(c) > 2 && c[0] == "api" && c[2] == "session.new_split" {
			out = append(out, c)
		}
	}
	return out
}

// The list is a narrow column the full height of the tab, at its right edge.
func TestDockAddsNarrowFullHeightColumn(t *testing.T) {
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
	calls := apiCalls(f)
	if n != 1 || len(calls) != 1 {
		t.Fatalf("docked %d, calls %v", n, calls)
	}
	var req struct {
		SessionID string  `json:"session_id"`
		Anchor    string  `json:"anchor_id"`
		Direction string  `json:"direction"`
		Side      string  `json:"side"`
		Ratio     float64 `json:"ratio"`
		Focus     bool    `json:"focus"`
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
	if req.SessionID != sess || req.Anchor != "block:01a24db4-f12f-76b2-ba65-34defaa5b501" || req.Direction != "horizontal" ||
		req.Side != "after" || req.Ratio != 0.8 || req.Focus || req.Layout.Block.Label != "mission" ||
		strings.Join(req.Layout.Block.Options.Command, " ") != "/bin/mission watch" {
		t.Fatalf("request %+v", req)
	}
}

func TestDockAnchorsAtTheWholeLayout(t *testing.T) {
	whole := node{Split: &split{ID: "split:ROOT", Before: &node{BlockID: "a"}, After: &node{BlockID: "b"}}}
	if got := rootID(&whole); got != "split:ROOT" {
		t.Fatalf("got %q", got)
	}
	if got := rootID(&node{BlockID: "block:ONLY"}); got != "block:ONLY" {
		t.Fatalf("got %q", got)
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

// Rex's "Autobalance splits" setting evens panes out when one opens, so dock
// must set the border itself after creating the column.
func TestDockResizesColumnAfterCreating(t *testing.T) {
	f := fake(t)
	f.Hook = func(_ context.Context, args []string) error {
		if len(args) > 2 && args[0] == "api" {
			f.Responses[strings.Join(args, " ")] = []byte(`{"block_ids":["block:NEW"]}`)
		}
		return nil
	}
	if _, err := Dock(context.Background(), f, sess, "/bin/mission"); err != nil {
		t.Fatal(err)
	}
	last := f.Calls[len(f.Calls)-1]
	if len(last) < 4 || last[2] != "session.resize_pane" {
		t.Fatalf("last call %v", last)
	}
	var req struct {
		Direction string  `json:"direction"`
		Before    string  `json:"before_block_id"`
		After     string  `json:"after_block_id"`
		Ratio     float64 `json:"ratio"`
	}
	json.Unmarshal([]byte(last[3]), &req)
	if req.Direction != "horizontal" || req.Before != "block:01a24db4-f12f-76b2-ba65-34defaa5b501" || req.After != "block:NEW" || req.Ratio != 0.8 {
		t.Fatalf("resize %+v", req)
	}
}
