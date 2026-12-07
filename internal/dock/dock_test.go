package dock

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"rex-mission-control/internal/rexcli"
)

const sess = "session:01a24db4-f12f-7334-bc88-f1a958cfd62f"

const (
	mainPane = "block:01a24db4-f12f-76b2-ba65-34defaa5b501" // the only pane of tab 1
	topRight = "block:01a24dfd-2c23-7d79-b2e1-ed6911259830" // top-right of tab 2, half the window wide
)

func fake(t *testing.T) *rexcli.FakeRunner {
	b, err := os.ReadFile("testdata/inspect.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"session inspect " + sess + " --json": b}}
	n := 0
	f.Hook = func(_ context.Context, args []string) error {
		if len(args) > 2 && args[0] == "api" && args[2] == "session.new_split" {
			n++
			f.Responses[strings.Join(args, " ")] = []byte(`{"block_ids":["block:NEW` + string(rune('0'+n)) + `"]}`)
		}
		if len(args) > 2 && args[0] == "api" && args[2] == "session.resize_pane" {
			f.Responses[strings.Join(args, " ")] = []byte(`{}`)
		}
		return nil
	}
	return f
}

type splitReq struct {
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

type resizeReq struct {
	Direction string  `json:"direction"`
	Before    string  `json:"before_block_id"`
	After     string  `json:"after_block_id"`
	Ratio     float64 `json:"ratio"`
}

// The list is a narrow column split off the right side of the top-right pane,
// as tall as that pane: a fifth of the window wide, at most half the pane.
func TestDockSplitsTopRightPaneSideways(t *testing.T) {
	f := fake(t)
	n, err := Dock(context.Background(), f, sess, "/bin/mission", 0.2, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	var splits []splitReq
	var resizes []resizeReq
	for _, c := range f.Calls {
		if len(c) < 4 || c[0] != "api" {
			continue
		}
		switch c[2] {
		case "session.new_split":
			var r splitReq
			json.Unmarshal([]byte(c[3]), &r)
			splits = append(splits, r)
		case "session.resize_pane":
			var r resizeReq
			json.Unmarshal([]byte(c[3]), &r)
			resizes = append(resizes, r)
		case "session.new_layer":
			t.Fatalf("dock made a floating box: %v", c)
		}
	}
	if n != 2 || len(splits) != 2 || len(resizes) != 2 {
		t.Fatalf("docked %d, splits %+v, resizes %+v", n, splits, resizes)
	}
	want := []struct {
		anchor string
		ratio  float64
	}{{mainPane, 0.8}, {topRight, 0.6}}
	for i, w := range want {
		s, r := splits[i], resizes[i]
		if s.Anchor != w.anchor || s.Direction != "horizontal" || s.Side != "after" || s.Focus ||
			math.Abs(s.Ratio-w.ratio) > 1e-9 || s.Layout.Block.Label != "mission" ||
			strings.Join(s.Layout.Block.Options.Command, " ") != "/bin/mission watch" {
			t.Fatalf("split %d: %+v", i, s)
		}
		// Rex's "Autobalance splits" evens new panes out; dock sets the border back.
		if r.Direction != "horizontal" || r.Before != w.anchor || !strings.HasPrefix(r.After, "block:NEW") || math.Abs(r.Ratio-w.ratio) > 1e-9 {
			t.Fatalf("resize %d: %+v", i, r)
		}
	}
}

func TestTopRightPicksRightmostThenTopmost(t *testing.T) {
	l := node{Split: &split{
		Before: &node{Rect: []float64{0, 0, 0.5, 1}, BlockID: "left"},
		After: &node{Split: &split{
			Before: &node{Rect: []float64{0.5, 0, 0.5, 0.5}, BlockID: "right-top"},
			After:  &node{Rect: []float64{0.5, 0.5, 0.5, 0.5}, BlockID: "right-bottom"},
		}},
	}}
	if got, w := topRightPane(&l); got != "right-top" || w != 0.5 {
		t.Fatalf("got %q %v", got, w)
	}
}

func TestUndockClosesOnlyMissionPanes(t *testing.T) {
	f := &rexcli.FakeRunner{Responses: map[string][]byte{"session inspect " + sess + " --json": []byte(
		`{"windows":[{"window_id":"window:W","layers":[{"kind":"tiled","blocks":[{"block_id":"block:A","label":"shell"},{"block_id":"block:M","label":"mission"}]}]}]}`)}}
	n, err := Undock(context.Background(), f, sess)
	if err != nil || n != 1 {
		t.Fatalf("closed %d %v", n, err)
	}
	if last := strings.Join(f.Calls[len(f.Calls)-1], " "); last != "block close block:M" {
		t.Fatalf("calls %v", f.Calls)
	}
}

// dock.width from the settings sets the list's share of the window.
func TestDockUsesWidthSetting(t *testing.T) {
	f := fake(t)
	if _, err := Dock(context.Background(), f, sess, "/bin/mission", 0.3, 0.5); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Calls {
		if len(c) >= 4 && c[2] == "session.new_split" {
			var r splitReq
			json.Unmarshal([]byte(c[3]), &r)
			if r.Anchor == mainPane && math.Abs(r.Ratio-0.7) > 1e-9 {
				t.Fatalf("ratio %v, want 0.7", r.Ratio)
			}
			return
		}
	}
	t.Fatal("no split")
}

func TestToggleDocksWhenEmptyAndUndocksWhenPresent(t *testing.T) {
	f := fake(t)
	docked, n, err := Toggle(context.Background(), f, sess, "/bin/mission", 0.2, 0.5)
	if err != nil || !docked || n != 2 {
		t.Fatalf("toggle dock: docked=%v n=%d err=%v", docked, n, err)
	}
	f2 := &rexcli.FakeRunner{Responses: map[string][]byte{"session inspect " + sess + " --json": []byte(
		`{"windows":[{"window_id":"window:W","layers":[{"kind":"tiled","blocks":[{"block_id":"block:M","label":"mission"}]}]}]}`)}}
	docked, n, err = Toggle(context.Background(), f2, sess, "/bin/mission", 0.2, 0.5)
	if err != nil || docked || n != 1 {
		t.Fatalf("toggle undock: docked=%v n=%d err=%v", docked, n, err)
	}
}
