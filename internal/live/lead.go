package live

import (
	"context"
	"sync"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/rexcli"
)

type LeadOptions struct {
	Recheck    time.Duration   // how often to re-read `rex hosts`; default 1 minute
	RecheckNow <-chan struct{} // optional signal to re-check hosts and keep filter immediately
	AlertPath  string          // optional alert hook; runs once per transition on the leader
	Feed       Options
}

// Lead returns what the leading list runs: a feed for the local server and
// one for each host in `rex hosts` that keep accepts (nil keeps every host),
// all merged into one channel. It re-reads `rex hosts` now and then, starts
// feeds for new or newly kept hosts, and stops feeds for hosts keep now
// rejects. The channel closes once ctx ends and every feed's rex process has
// stopped.
func Lead(s Streamer, r rexcli.Runner, keep func(host string) bool, o LeadOptions) func(ctx context.Context) <-chan collect.HostResult {
	if o.Recheck == 0 {
		o.Recheck = time.Minute
	}
	if keep == nil {
		keep = func(string) bool { return true }
	}
	return func(ctx context.Context) <-chan collect.HostResult {
		out := make(chan collect.HostResult, 16)
		var alerter *Alerter
		if o.AlertPath != "" {
			alerter = NewAlerter(o.AlertPath)
		}
		var wg sync.WaitGroup
		feeds := map[string]context.CancelFunc{}
		start := func(host string) {
			if _, running := feeds[host]; running || !keep(host) {
				return
			}
			fctx, fcancel := context.WithCancel(ctx)
			feeds[host] = fcancel
			wg.Add(1)
			go func() {
				defer wg.Done()
				for res := range Feed(fctx, s, host, o.Feed) {
					if alerter != nil {
						alerter.ObserveHost(res.Host, res.Sessions)
					}
					select {
					case out <- res:
					case <-ctx.Done():
					}
				}
			}()
		}
		check := func() {
			for host, fcancel := range feeds {
				if !keep(host) {
					fcancel()
					delete(feeds, host)
					if alerter != nil {
						alerter.ObserveHost(host, nil)
					}
				}
			}
			start("")
			hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			hosts, err := rexcli.Hosts(hctx, r)
			cancel()
			if err != nil {
				return // keep the feeds we have; try again at the next check
			}
			for _, h := range hosts {
				start(h)
			}
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			check()
			t := time.NewTicker(o.Recheck)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					check()
				case <-o.RecheckNow:
					check()
				case <-ctx.Done():
					return
				}
			}
		}()
		go func() { wg.Wait(); close(out) }()
		return out
	}
}
