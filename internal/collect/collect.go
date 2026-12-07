// Package collect gathers Claude Code sessions from Rex servers.
package collect

import (
	"context"
	"sort"
	"strings"

	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

// CollectHost returns every Claude Code session on one Rex server.
func CollectHost(ctx context.Context, c rexcli.Client) ([]model.Session, error) {
	ss, _, err := collectHost(ctx, c)
	return ss, err
}

// collectHost also returns the ids of every Rex session on the server,
// Claude or not, sorted, so watch can follow them without asking again.
func collectHost(ctx context.Context, c rexcli.Client) ([]model.Session, []string, error) {
	snap, err := c.Snapshot(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, 0, len(snap))
	var out []model.Session
	for _, s := range snap {
		ids = append(ids, s.ID)
		for _, b := range s.Blocks {
			if !strings.HasPrefix(b.Block.Flavor, "com.superlogical.terminal") {
				continue
			}
			if ss := fromSnap(c.Host, s.ID, b); ss != nil {
				out = append(out, *ss)
			}
		}
	}
	sort.Strings(ids)
	return out, ids, nil
}

// fromSnap returns the pane's session, or nil when it isn't Claude Code.
func fromSnap(host, sessionID string, b rexcli.SnapBlock) *model.Session {
	if len(b.Records) == 0 {
		return nil
	}
	state, kind, msg, since, ok := model.FromRecords(b.Records, b.FgName)
	if !ok {
		return nil
	}
	dir := b.Pwd
	if dir == "" {
		dir = b.FgCwd // claude started directly in the pane, with no shell to report the folder
	}
	return &model.Session{
		Host: host, SessionID: sessionID, WindowID: b.Block.WindowID, BlockID: b.Block.ID,
		State: state, Kind: kind, Msg: msg, Topic: b.Title, Dir: dir,
		Project: model.ProjectName(dir, host == ""), Since: since,
	}
}
