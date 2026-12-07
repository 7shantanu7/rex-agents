package hub

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/model"
)

// sockPath returns a short socket path (macOS limits them to 104 bytes).
func sockPath(t *testing.T) string {
	d, err := os.MkdirTemp("/tmp", "hub")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return filepath.Join(d, "s")
}

// fakeLead counts how often it is started and lets the test push results.
type fakeLead struct {
	starts atomic.Int32
	push   chan collect.HostResult
}

func newLead() *fakeLead { return &fakeLead{push: make(chan collect.HostResult, 8)} }

func (f *fakeLead) run(ctx context.Context) <-chan collect.HostResult {
	f.starts.Add(1)
	out := make(chan collect.HostResult)
	go func() {
		defer close(out)
		for {
			select {
			case r := <-f.push:
				select {
				case out <- r:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func next(t *testing.T, ch <-chan collect.HostResult) collect.HostResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("no result")
	}
	return collect.HostResult{}
}

func result(host, topic string) collect.HostResult {
	return collect.HostResult{Host: host, SessionIDs: []string{"session:S"},
		Sessions: []model.Session{{Host: host, BlockID: "block:" + topic, State: model.Blocked, Topic: topic, Since: time.Unix(1700000000, 0)}}}
}

func TestFirstListLeadsAndGetsItsOwnResults(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := newLead()
	ch := Start(ctx, sockPath(t), l.run)
	l.push <- result("", "a")
	if r := next(t, ch); r.Sessions[0].Topic != "a" || l.starts.Load() != 1 {
		t.Fatalf("got %+v starts %d", r, l.starts.Load())
	}
}

// A second list doesn't start feeds: it gets the latest state at once, then
// every update, from the first list.
func TestSecondListFollows(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := sockPath(t)
	l1, l2 := newLead(), newLead()
	ch1 := Start(ctx, p, l1.run)
	l1.push <- result("", "a")
	l1.push <- result("Oracle_Server", "r")
	next(t, ch1)
	next(t, ch1)

	ch2 := Start(ctx, p, l2.run)
	got := map[string]string{}
	for i := 0; i < 2; i++ {
		r := next(t, ch2)
		got[r.Host] = r.Sessions[0].Topic
	}
	if got[""] != "a" || got["Oracle_Server"] != "r" {
		t.Fatalf("latest state not sent: %v", got)
	}
	l1.push <- result("", "b")
	if r := next(t, ch2); r.Sessions[0].Topic != "b" || r.Sessions[0].State != model.Blocked || !r.Sessions[0].Since.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("update %+v", r)
	}
	if l2.starts.Load() != 0 {
		t.Fatal("follower started its own feeds")
	}
}

func TestErrorsReachFollowers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := sockPath(t)
	l1 := newLead()
	ch1 := Start(ctx, p, l1.run)
	time.Sleep(50 * time.Millisecond) // let the first list lead
	ch2 := Start(ctx, p, newLead().run)
	time.Sleep(100 * time.Millisecond) // let the follower connect
	l1.push <- collect.HostResult{Host: "Oracle_Server", Err: errors.New("ssh: refused")}
	next(t, ch1)
	if r := next(t, ch2); r.Err == nil || r.Err.Error() != "ssh: refused" {
		t.Fatalf("got %+v", r)
	}
}

// When the leading list closes, a follower takes over and starts the feeds.
func TestFollowerTakesOverWhenLeaderQuits(t *testing.T) {
	p := sockPath(t)
	ctx1, cancel1 := context.WithCancel(context.Background())
	l1 := newLead()
	Start(ctx1, p, l1.run)
	time.Sleep(50 * time.Millisecond)

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	l2 := newLead()
	ch2 := Start(ctx2, p, l2.run)
	time.Sleep(100 * time.Millisecond)
	cancel1()

	deadline := time.Now().Add(3 * time.Second)
	for l2.starts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if l2.starts.Load() != 1 {
		t.Fatal("follower did not take over")
	}
	l2.push <- result("", "c")
	if r := next(t, ch2); r.Sessions[0].Topic != "c" {
		t.Fatalf("got %+v", r)
	}
}

// A socket file left by a list that crashed doesn't block the next one.
func TestStaleSocketIsReplaced(t *testing.T) {
	p := sockPath(t)
	ln, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close() // the file stays, with nobody listening
	if _, err := os.Stat(p); err != nil {
		t.Fatal("stale socket file not left behind")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := newLead()
	ch := Start(ctx, p, l.run)
	l.push <- result("", "d")
	if r := next(t, ch); r.Sessions[0].Topic != "d" {
		t.Fatalf("got %+v", r)
	}
}

func TestStartClosesOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := Start(ctx, sockPath(t), newLead().run)
	cancel()
	select {
	case _, open := <-ch:
		for open {
			_, open = <-ch
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not closed")
	}
}

// The leading list's channel closes only after its feeds have stopped, so
// quitting leaves no rex process behind.
func TestLeaderWaitsForFeedsToStop(t *testing.T) {
	var stopped atomic.Bool
	lead := func(ctx context.Context) <-chan collect.HostResult {
		ch := make(chan collect.HostResult)
		go func() {
			<-ctx.Done()
			time.Sleep(100 * time.Millisecond) // a rex process taking a moment to exit
			stopped.Store(true)
			close(ch)
		}()
		return ch
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := Start(ctx, sockPath(t), lead)
	time.Sleep(50 * time.Millisecond)
	cancel()
	for range ch {
	}
	if !stopped.Load() {
		t.Fatal("closed before the feeds stopped")
	}
}

func TestPanesReachFollowers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := sockPath(t)
	l1 := newLead()
	Start(ctx, p, l1.run)
	time.Sleep(50 * time.Millisecond)
	ch2 := Start(ctx, p, newLead().run)
	time.Sleep(100 * time.Millisecond)
	l1.push <- collect.HostResult{Panes: []string{"block:ME"}}
	if r := next(t, ch2); !r.HasPane("block:ME") {
		t.Fatalf("got %+v", r)
	}
}

func TestFollowerRefreshPokesLeader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := sockPath(t)
	var pokes atomic.Int32
	l1 := newLead()
	_, refresh1 := Connect(ctx, p, l1.run, func() { pokes.Add(1) })
	time.Sleep(50 * time.Millisecond)
	_, refresh2 := Connect(ctx, p, newLead().run, nil)
	time.Sleep(100 * time.Millisecond)

	refresh1()
	refresh2()
	deadline := time.Now().Add(2 * time.Second)
	for pokes.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pokes.Load() != 2 {
		t.Fatalf("leader poked %d times, want 2", pokes.Load())
	}
}
