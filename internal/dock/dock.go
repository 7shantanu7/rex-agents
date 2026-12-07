// Package dock adds or removes the mission list pane in every tab.
package dock

import (
	"context"
	"encoding/json"

	"rex-mission-control/internal/rexcli"
)

const Label = "mission"

type node struct {
	Rect    []float64 `json:"rect"`
	BlockID string    `json:"block_id"`
	Split   *split    `json:"split"`
}

type split struct {
	ID     string `json:"split_id"`
	Before *node  `json:"before"`
	After  *node  `json:"after"`
}

type layout struct {
	Windows []struct {
		WindowID string `json:"window_id"`
		Layers   []struct {
			Kind   string `json:"kind"`
			Layout *node  `json:"layout"`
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

// rootID is the id of the whole tiled layout: its top split, or its only block.
// Splitting against it gives a column the full height of the tab.
func rootID(n *node) string {
	if n == nil {
		return ""
	}
	if n.Split != nil {
		return n.Split.ID
	}
	return n.BlockID
}

// firstBlock is any block of a layout (the leftmost-topmost one).
func firstBlock(n *node) string {
	for n != nil && n.Split != nil {
		n = n.Split.Before
	}
	if n == nil {
		return ""
	}
	return n.BlockID
}

// Width is the share of the tab the list column takes.
const Width = 0.2

// Dock opens `bin watch` as a narrow, full-height column at the right edge of
// every window in the session that has no mission pane yet. It returns how
// many it opened.
func Dock(ctx context.Context, r rexcli.Runner, sessionID, bin string) (int, error) {
	l, err := inspect(ctx, r, sessionID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, w := range l.Windows {
		has := false
		var tiled *node
		for _, ly := range w.Layers {
			if ly.Kind == "tiled" && tiled == nil {
				tiled = ly.Layout
			}
			for _, b := range ly.Blocks {
				if b.Label == Label {
					has = true
				}
			}
		}
		a := rootID(tiled)
		if has || a == "" {
			continue
		}
		req, _ := json.Marshal(map[string]any{
			"session_id": sessionID, "anchor_id": a,
			"direction": "horizontal", "side": "after", "ratio": 1 - Width, "focus": false,
			"layout": map[string]any{"block": map[string]any{
				"flavor": "com.superlogical.terminal.shell", "label": Label,
				"options": map[string]any{"command": []string{bin, "watch"}},
			}},
		})
		out, err := r.Run(ctx, "api", "call", "session.new_split", string(req))
		if err != nil {
			return n, err
		}
		// Rex's "Autobalance splits" evens panes out when one opens; set the
		// border ourselves so the list stays narrow.
		var made struct {
			BlockIDs []string `json:"block_ids"`
		}
		if json.Unmarshal(out, &made) == nil && len(made.BlockIDs) > 0 {
			if left := firstBlock(tiled); left != "" {
				rz, _ := json.Marshal(map[string]any{
					"session_id": sessionID, "direction": "horizontal",
					"before_block_id": left, "after_block_id": made.BlockIDs[0], "ratio": 1 - Width,
				})
				if _, err := r.Run(ctx, "api", "call", "session.resize_pane", string(rz)); err != nil {
					return n, err
				}
			}
		}
		n++
	}
	return n, nil
}

// Undock closes every mission pane in the session and returns how many.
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
