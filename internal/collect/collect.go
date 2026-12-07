// Package collect gathers Claude Code sessions from Rex servers.
package collect

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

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
	r := FromSnapshot(c.Host, snap)
	return r.Sessions, r.SessionIDs, nil
}

// FromSnapshot turns one host's snapshot (from a one-shot read or a feed line)
// into its result: the Claude Code sessions and every Rex session id, sorted.
func FromSnapshot(host string, snap []rexcli.SnapSession) HostResult {
	r := HostResult{Host: host, SessionIDs: make([]string, 0, len(snap))}
	for _, s := range snap {
		r.SessionIDs = append(r.SessionIDs, s.ID)
		for _, b := range s.Blocks {
			if !strings.HasPrefix(b.Block.Flavor, "com.superlogical.terminal") {
				continue
			}
			r.Panes = append(r.Panes, b.Block.ID)
			if ss := fromSnap(host, s.ID, b); ss != nil {
				r.Sessions = append(r.Sessions, *ss)
			}
		}
	}
	sort.Strings(r.SessionIDs)
	return r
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
		State: state, Kind: kind, Msg: clean(msg), Topic: clean(b.Title), Dir: dir,
		Project: model.ProjectName(dir, host == ""), Subagents: model.Subagents(b.Records, b.FgName), Since: since,
	}
}

// clean makes a title safe to draw: escape codes go, control characters and
// line breaks become spaces, and runs of spaces become one.
func clean(s string) string {
	s = ansi.Strip(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
