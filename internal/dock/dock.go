// Package dock adds or removes the mission list in every tab, as a small
// floating box in the top-right corner.
package dock

import (
	"context"
	"encoding/json"

	"rex-mission-control/internal/rexcli"
)

const Label = "mission"

// Bounds is where the box sits, as [x, y, w, h] fractions of the window:
// a fifth of the width and a quarter of the height, in the top-right corner.
var Bounds = [4]float64{0.79, 0.01, 0.2, 0.25}

type layout struct {
	Windows []struct {
		WindowID string `json:"window_id"`
		Layers   []struct {
			Blocks []struct {
				BlockID string `json:"block_id"`
				Label   string `json:"label"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

func inspect(ctx context.Context, r rexcli.Runner, sessionID string) (layout, error) {
	var l layout
	out, err := r.Run(ctx, "session", "inspect", sessionID, "--json")
	if err != nil {
		return l, err
	}
	return l, json.Unmarshal(out, &l)
}

// Dock opens `bin watch` in a floating box in the top-right corner of every
// window in the session that has no mission list yet. Floating boxes sit in
// front of the panes and don't change their sizes. It returns how many it opened.
func Dock(ctx context.Context, r rexcli.Runner, sessionID, bin string) (int, error) {
	l, err := inspect(ctx, r, sessionID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, w := range l.Windows {
		has := false
		for _, ly := range w.Layers {
			for _, b := range ly.Blocks {
				if b.Label == Label {
					has = true
				}
			}
		}
		if has {
			continue
		}
		req, _ := json.Marshal(map[string]any{
			"session_id": sessionID, "window_id": w.WindowID,
			"bounds": Bounds[:], "focus": false,
			"layout": map[string]any{"block": map[string]any{
				"flavor": "com.superlogical.terminal.shell", "label": Label,
				"options": map[string]any{"command": []string{bin, "watch"}},
			}},
		})
		if _, err := r.Run(ctx, "api", "call", "session.new_layer", string(req)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Undock closes every mission list in the session and returns how many.
func Undock(ctx context.Context, r rexcli.Runner, sessionID string) (int, error) {
	l, err := inspect(ctx, r, sessionID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, w := range l.Windows {
		for _, ly := range w.Layers {
			for _, b := range ly.Blocks {
				if b.Label == Label {
					if _, err := r.Run(ctx, "block", "close", b.BlockID); err != nil {
						return n, err
					}
					n++
				}
			}
		}
	}
	return n, nil
}
