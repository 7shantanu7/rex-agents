package live

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"rex-mission-control/internal/rexcli"
)

// hostStreamer records which hosts it was asked for and sends each one
// snapshot line.
type hostStreamer struct {
	mu    sync.Mutex
	hosts []string
}

func (h *hostStreamer) Stream(ctx context.Context, host string) (io_ReadCloser, error) {
	h.mu.Lock()
	h.hosts = append(h.hosts, host)
	h.mu.Unlock()
	return blockingReader(ctx, snapLine+"\n"), nil
}

func (h *hostStreamer) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := append([]string(nil), h.hosts...)
	sort.Strings(out)
	return out
}

func hostsRunner(list string) *rexcli.FakeRunner {
	return &rexcli.FakeRunner{Responses: map[string][]byte{"hosts": []byte("LABEL  ENDPOINTS  SOURCE\n" + list)}}
}

func TestLeadFeedsLocalAndEachKeptHost(t *testing.T) {
	hs := &hostStreamer{}
	r := hostsRunner("Oracle_Server  ssh://u@h  stored\nLab  ssh://u@l  stored\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Lead(hs, r, func(h string) bool { return h != "Lab" }, LeadOptions{})(ctx)
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case res := <-ch:
			seen[res.Host] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("seen %v", seen)
		}
	}
	if got := hs.got(); len(got) != 2 || got[0] != "" || got[1] != "Oracle_Server" {
		t.Fatalf("feeds %q", got)
	}
}

// A host added to `rex hosts` later gets a feed at the next check; a feed
// is never started twice for one host.
func TestLeadPicksUpNewHosts(t *testing.T) {
	hs := &hostStreamer{}
	var mu sync.Mutex
	list := ""
	r := &rexcli.FakeRunner{Handler: func(args []string) ([]byte, error, bool) {
		mu.Lock()
		defer mu.Unlock()
		return []byte("LABEL  ENDPOINTS  SOURCE\n" + list), nil, true
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Lead(hs, r, nil, LeadOptions{Recheck: 20 * time.Millisecond})(ctx)
	go func() {
		for range ch {
		}
	}()
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	list = "New  ssh://u@n  stored\n"
	mu.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for len(hs.got()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	if got := hs.got(); len(got) != 2 || got[1] != "New" {
		t.Fatalf("feeds %q", got)
	}
}

func TestLeadClosesAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := Lead(&hostStreamer{}, hostsRunner(""), nil, LeadOptions{})(ctx)
	cancel()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, open := <-ch:
			if !open {
				return
			}
		case <-deadline:
			t.Fatal("not closed")
		}
	}
}
