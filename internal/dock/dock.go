// Package dock adds or removes the mission list in every tab, as a narrow
// column split off the right side of the tab's top-right pane.
package dock

import (
	"context"
	"encoding/json"
	"math"

	"rex-mission-control/internal/rexcli"
)

const Label = "mission"

type node struct {
	Rect    []float64 `json:"rect"`
	BlockID string    `json:"block_id"`
	Split   *split    `json:"split"`
}

type split struct {
	Before *node `json:"before"`
	After  *node `json:"after"`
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

// topRightPane is the block whose right edge is furthest right, the topmost
// of those, and its width as a fraction of the window.
func topRightPane(n *node) (id string, width float64) {
	bestR, bestT := -1.0, 2.0
	var walk func(*node)
	walk = func(n *node) {
		if n == nil {
			return
		}
		if n.Split != nil {
			walk(n.Split.Before)
			walk(n.Split.After)
			return
		}
		if n.BlockID == "" || len(n.Rect) != 4 {
			return
		}
		const eps = 1e-6
		right, top := n.Rect[0]+n.Rect[2], n.Rect[1]
		if right > bestR+eps || (right > bestR-eps && top < bestT) {
			id, width, bestR, bestT = n.BlockID, n.Rect[2], right, top
		}
	}
	walk(n)
	return id, width
}

// ratio is the share of the pane that stays with it: the list gets width of
// the window, but no more than maxShare of the pane.
func ratio(paneWidth, width, maxShare float64) float64 {
	share := maxShare
	if paneWidth > 0 {
		share = math.Min(maxShare, width/paneWidth)
	}
	return math.Round((1-share)*1000) / 1000
}

// Dock opens `bin watch` as a narrow column on the right side of the
// top-right pane of every window in the session that has no list yet.
// The list takes width of the window (0.2 is a fifth), but never more than
// maxShare of the pane it splits. It returns how many it opened.
func Dock(ctx context.Context, r rexcli.Runner, sessionID, bin string, width, maxShare float64) (int, error) {
	l, err := inspect(ctx, r, sessionID)
	if err != nil {
		return 0, err
	}
	return dockLayout(ctx, r, sessionID, bin, width, maxShare, l)
}

func dockLayout(ctx context.Context, r rexcli.Runner, sessionID, bin string, width, maxShare float64, l layout) (int, error) {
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
		anchor, paneWidth := topRightPane(tiled)
		if has || anchor == "" {
			continue
		}
		keep := ratio(paneWidth, width, maxShare)
		req, _ := json.Marshal(map[string]any{
			"session_id": sessionID, "anchor_id": anchor,
			"direction": "horizontal", "side": "after", "ratio": keep, "focus": false,
			"layout": map[string]any{"block": map[string]any{
				"flavor": "com.superlogical.terminal.shell", "label": Label,
				"options": map[string]any{"command": []string{bin, "watch"}},
			}},
		})
		out, err := r.Run(ctx, "api", "call", "session.new_split", string(req))
		if err != nil {
			return n, err
		}
		n++
		// Rex's "Autobalance splits" evens panes out when one opens; set the
		// border ourselves so the list stays narrow.
		var made struct {
			BlockIDs []string `json:"block_ids"`
		}
		if json.Unmarshal(out, &made) == nil && len(made.BlockIDs) > 0 {
			rz, _ := json.Marshal(map[string]any{
				"session_id": sessionID, "direction": "horizontal",
				"before_block_id": anchor, "after_block_id": made.BlockIDs[0], "ratio": keep,
			})
			if _, err := r.Run(ctx, "api", "call", "session.resize_pane", string(rz)); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// Undock closes every mission list in the session and returns how many.
func Undock(ctx context.Context, r rexcli.Runner, sessionID string) (int, error) {
	l, err := inspect(ctx, r, sessionID)
	if err != nil {
		return 0, err
	}
	return undockLayout(ctx, r, l)
}

// Toggle closes every mission list if any tab in the session has one, or docks
// every tab otherwise. docked is true when it opened lists, false when it closed them.
func Toggle(ctx context.Context, r rexcli.Runner, sessionID, bin string, width, maxShare float64) (docked bool, n int, err error) {
	l, err := inspect(ctx, r, sessionID)
	if err != nil {
		return false, 0, err
	}
	for _, w := range l.Windows {
		for _, ly := range w.Layers {
			for _, b := range ly.Blocks {
				if b.Label == Label {
					n, err = undockLayout(ctx, r, l)
					return false, n, err
				}
			}
		}
	}
	n, err = dockLayout(ctx, r, sessionID, bin, width, maxShare, l)
	return true, n, err
}

func undockLayout(ctx context.Context, r rexcli.Runner, l layout) (int, error) {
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
