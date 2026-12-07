package rexcli

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
)

var (
	//go:embed snapshot.lua
	snapshotLib string
	//go:embed snapshot_once.lua
	snapshotOnce string
	//go:embed feed.lua
	feedLoop string

	snapshotScript = snapshotLib + "\n" + snapshotOnce
	feedScript     = snapshotLib + "\n" + feedLoop
)

// FeedArgs are the rex arguments that run the feed on a host ("" is local):
// a snapshot line now, and another each time something changes.
func FeedArgs(host string) []string {
	return FeedArgsEvery(host, 30)
}

// FeedArgsEvery is FeedArgs with a custom safety-net refresh interval in
// seconds (default 30 when <= 0).
func FeedArgsEvery(host string, refreshSeconds int) []string {
	if refreshSeconds <= 0 {
		refreshSeconds = 30
	}
	script := fmt.Sprintf("local REFRESH_SECONDS = %d\n%s", refreshSeconds, feedScript)
	args := []string{"do", "-e", script, "--all"}
	if host != "" {
		args = append([]string{"-S", host}, args...)
	}
	return args
}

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
	out, err := c.run(ctx, "do", "-e", snapshotScript, "--json")
	if err != nil {
		return nil, err
	}
	return ParseSnapshot(out)
}

type rawSnap struct {
	Error    string `json:"error"`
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

// ParseSnapshot decodes one snapshot (the one-shot output or one feed line).
// A script that failed reports {"error": ...}, returned as an error.
func ParseSnapshot(b []byte) ([]SnapSession, error) {
	var v rawSnap
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("bad snapshot from rex: %w", err)
	}
	if v.Error != "" {
		return nil, errors.New(v.Error)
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
