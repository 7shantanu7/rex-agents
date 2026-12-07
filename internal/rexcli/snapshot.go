package rexcli

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"net/url"
)

//go:embed snapshot.lua
var snapshotScript string

// SnapBlock is one terminal pane as the snapshot script read it.
type SnapBlock struct {
	Block   BlockInfo
	Records []StatusRecord
	FgName  string // foreground process name
	FgCwd   string // foreground process folder
	Title   string
	Pwd     string // the folder the terminal reported, as a plain path
}

// SnapSession is one Rex session and its terminal panes.
type SnapSession struct {
	ID     string
	Blocks []SnapBlock
}

// Snapshot reads every session and terminal pane on the server in one rex call.
func (c Client) Snapshot(ctx context.Context) ([]SnapSession, error) {
	var v struct {
		Sessions jsonList[struct {
			ID     string `json:"session_id"`
			Blocks jsonList[struct {
				BlockInfo
				Status  *rawStatus `json:"program_status"`
				Process *struct {
					Foreground owner `json:"foreground"`
				} `json:"process"`
				Title *struct {
					Title string `json:"title"`
				} `json:"title"`
				Pwd *struct {
					Pwd string `json:"pwd"`
				} `json:"pwd"`
			}] `json:"blocks"`
		}] `json:"sessions"`
	}
	if err := c.json(ctx, &v, "do", "-e", snapshotScript, "--json"); err != nil {
		return nil, err
	}
	out := make([]SnapSession, 0, len(v.Sessions))
	for _, s := range v.Sessions {
		ss := SnapSession{ID: s.ID}
		for _, b := range s.Blocks {
			sb := SnapBlock{Block: b.BlockInfo}
			if b.Status != nil {
				sb.Records = b.Status.records()
			}
			if b.Process != nil {
				sb.FgName, sb.FgCwd = b.Process.Foreground.program(), b.Process.Foreground.Cwd
			}
			if b.Title != nil {
				sb.Title = b.Title.Title
			}
			if b.Pwd != nil {
				sb.Pwd = plainPath(b.Pwd.Pwd)
			}
			ss.Blocks = append(ss.Blocks, sb)
		}
		out = append(out, ss)
	}
	return out, nil
}

// jsonList decodes a JSON array, and also {} as empty: Lua cannot tell an
// empty list from an empty table, so the snapshot may send either.
type jsonList[T any] []T

func (l *jsonList[T]) UnmarshalJSON(b []byte) error {
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '{' {
		*l = nil
		return nil
	}
	var v []T
	err := json.Unmarshal(b, &v)
	*l = v
	return err
}

func plainPath(p string) string {
	if u, err := url.Parse(p); err == nil && u.Scheme == "file" {
		return u.Path
	}
	return p
}
