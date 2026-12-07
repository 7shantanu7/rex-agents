package live

import (
	"context"
	"sync"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/rexcli"
)

type LeadOptions struct {
	Recheck time.Duration // how often to re-read `rex hosts`; default 1 minute
	Feed    Options
}

// Lead returns what the leading list runs: a feed for the local server and
// one for each host in `rex hosts` that keep accepts (nil keeps every host),
// all merged into one channel. It re-reads `rex hosts` now and then and
// starts feeds for new hosts. The channel closes once ctx ends and every
// feed's rex process has stopped.
func Lead(s Streamer, r rexcli.Runner, keep func(host string) bool, o LeadOptions) func(ctx context.Context) <-chan collect.HostResult {
	if o.Recheck == 0 {
		o.Recheck = time.Minute
	}
	if keep == nil {
		keep = func(string) bool { return true }
	}
	return func(ctx context.Context) <-chan collect.HostResult {
		out := make(chan collect.HostResult, 16)
		var wg sync.WaitGroup
		started := map[string]bool{}
		start := func(host string) {
			if started[host] || !keep(host) {
				return
			}
			started[host] = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				for res := range Feed(ctx, s, host, o.Feed) {
					select {
					case out <- res:
					case <-ctx.Done():
					}
				}
			}()
		}
		check := func() {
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
			start("")
			check()
			t := time.NewTicker(o.Recheck)
			defer t.Stop()
			for {
				select {
				case <-t.C:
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
