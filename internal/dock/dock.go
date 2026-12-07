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

// anchor is the block at the top of the rightmost column.
func anchor(n *node) string {
	best, bestR, bestT := "", -1.0, 2.0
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
		right, top := n.Rect[0]+n.Rect[2], n.Rect[1]
		const eps = 1e-6
		if right > bestR+eps || (right > bestR-eps && top < bestT) {
			best, bestR, bestT = n.BlockID, right, top
		}
	}
	walk(n)
	return best
}

// Dock opens `bin watch` above the top-right pane of every window in the
// session that has no mission pane yet. It returns how many it opened.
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
		a := anchor(tiled)
		if has || a == "" {
			continue
		}
		if _, err := r.Run(ctx, "split", "-s", sessionID, "-b", a, "--split=above", "--ratio", "25",
			"--focus=false", "--label", Label, "--keep-open", "--", bin, "watch"); err != nil {
			return n, err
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
