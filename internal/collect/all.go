package collect

import (
	"context"
	"sort"
	"sync"
	"time"

	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

// HostResult is what one server returned. Host "" is the local server.
type HostResult struct {
	Host       string
	Sessions   []model.Session
	SessionIDs []string // every Rex session on the host
	Panes      []string // every terminal pane on the host
	Err        error
}

// HasPane reports whether the host has the terminal pane id.
func (r HostResult) HasPane(id string) bool {
	for _, p := range r.Panes {
		if p == id {
			return true
		}
	}
	return false
}

// CollectAll collects the local server and every host in `rex hosts` in
// parallel, each under its own timeout, so one slow host can't hold up the rest.
// Results are local first, then hosts in `rex hosts` order.
//
// keep, when not nil, picks the hosts to collect ("" is the local server).
func CollectAll(ctx context.Context, r rexcli.Runner, perHost time.Duration, keep func(host string) bool) []HostResult {
	hctx, cancel := context.WithTimeout(ctx, perHost)
	hosts, _ := rexcli.Hosts(hctx, r) // no hosts command or none configured: local only
	cancel()
	all := append([]string{""}, hosts...)
	if keep != nil {
		kept := all[:0]
		for _, h := range all {
			if keep(h) {
				kept = append(kept, h)
			}
		}
		all = kept
	}

	res := make([]HostResult, len(all))
	var wg sync.WaitGroup
	for i, h := range all {
		wg.Add(1)
		go func(i int, h string) {
			defer wg.Done()
			res[i] = CollectOne(ctx, r, h, perHost)
		}(i, h)
	}
	wg.Wait()
	return res
}

// CollectOne collects one host under a timeout.
func CollectOne(ctx context.Context, r rexcli.Runner, host string, timeout time.Duration) HostResult {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ss, ids, err := collectHost(cctx, rexcli.Client{R: r, Host: host})
	if err == nil && cctx.Err() != nil {
		err = cctx.Err()
	}
	SortSessions(ss)
	return HostResult{Host: host, Sessions: ss, SessionIDs: ids, Err: err}
}

// SortSessions orders by state group, then project, then newest first.
func SortSessions(ss []model.Session) {
	sort.SliceStable(ss, func(i, j int) bool {
		a, b := ss[i], ss[j]
		if a.State != b.State {
			return a.State < b.State
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Since.After(b.Since)
	})
}

// Flatten merges all hosts' sessions into one sorted list.
func Flatten(res []HostResult) []model.Session {
	var out []model.Session
	for _, r := range res {
		out = append(out, r.Sessions...)
	}
	SortSessions(out)
	return out
}
