// Package collect gathers Claude Code sessions from Rex servers.
package collect

import (
	"context"
	"strings"
	"sync"

	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

const maxParallel = 8

// CollectHost returns every Claude Code session on one Rex server.
func CollectHost(ctx context.Context, c rexcli.Client) ([]model.Session, error) {
	sessions, err := c.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	type job struct {
		session string
		block   rexcli.BlockInfo
	}
	var jobs []job
	for _, s := range sessions {
		blocks, err := c.Blocks(ctx, s.ID)
		if err != nil {
			return nil, err
		}
		for _, b := range blocks {
			if strings.HasPrefix(b.Flavor, "com.superlogical.terminal") {
				jobs = append(jobs, job{s.ID, b})
			}
		}
	}

	results := make([]*model.Session, len(jobs))
	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = collectBlock(ctx, c, j.session, j.block)
		}(i, j)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var out []model.Session
	for _, r := range results {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

// collectBlock returns the block's session, or nil when it isn't Claude Code
// or can't be read (a pane closing mid-collect is normal).
func collectBlock(ctx context.Context, c rexcli.Client, sessionID string, b rexcli.BlockInfo) *model.Session {
	recs, err := c.ProgramStatus(ctx, b.ID)
	if err != nil || len(recs) == 0 {
		return nil
	}
	fg, _ := c.Foreground(ctx, b.ID)
	state, kind, msg, since, ok := model.FromRecords(recs, fg)
	if !ok {
		return nil
	}
	title, _, _ := c.Title(ctx, b.ID)
	dir, _ := c.Pwd(ctx, b.ID)
	return &model.Session{
		Host: c.Host, SessionID: sessionID, WindowID: b.WindowID, BlockID: b.ID,
		State: state, Kind: kind, Msg: msg, Topic: title, Dir: dir,
		Project: model.ProjectName(dir, c.Host == ""), Since: since,
	}
}
