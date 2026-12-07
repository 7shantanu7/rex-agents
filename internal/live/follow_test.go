package live

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func line(t *testing.T, name string) []byte {
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fakeStreamer returns the queued streams in order; once they run out it blocks until ctx ends.
type fakeStreamer struct {
	mu      sync.Mutex
	streams [][]byte
	errs    []error
	calls   int
}

func (f *fakeStreamer) Stream(ctx context.Context, host string) (io.ReadCloser, error) {
	f.mu.Lock()
	i := f.calls
	f.calls++
	f.mu.Unlock()
	if i < len(f.errs) && f.errs[i] != nil {
		return nil, f.errs[i]
	}
	if i < len(f.streams) {
		return io.NopCloser(bytes.NewReader(f.streams[i])), nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func recv(t *testing.T, ch <-chan Signal, within time.Duration) (Signal, bool) {
	select {
	case s := <-ch:
		return s, true
	case <-time.After(within):
		return Signal{}, false
	}
}

func TestIsRelevant(t *testing.T) {
	if !IsRelevant(line(t, "status_changed.json")) {
		t.Fatal("status change not relevant")
	}
	for _, n := range []string{"client_connected.json", "pwd_changed.json"} {
		if IsRelevant(line(t, n)) {
			t.Fatalf("%s counted as relevant (would make the list refresh itself)", n)
		}
	}
	if IsRelevant([]byte(`{"type":"client_joined","payload":{}}`)) {
		t.Fatal("client_joined counted as relevant: every rex call makes one")
	}
	for _, s := range []string{
		`{"type":"session_event","payload":{"event":{"type":"block_created","payload":{}}}}`,
		`{"type":"session_event","payload":{"event":{"type":"block_closed","payload":{}}}}`,
		`{"type":"session_event","payload":{"event":{"type":"block_event","payload":{"name":"title_changed"}}}}`,
		`{"type":"session_event","payload":{"event":{"type":"block_event","payload":{"name":"program_status_removed"}}}}`,
		`{"type":"session_created","payload":{"session_id":"session:N"}}`,
		`{"type":"session_destroyed","payload":{"session_id":"session:N"}}`,
	} {
		if !IsRelevant([]byte(s)) {
			t.Fatalf("not relevant: %s", s)
		}
	}
}

func TestFollowReconnectsAfterEOF(t *testing.T) {
	fs := &fakeStreamer{streams: [][]byte{{}, line(t, "status_changed.json")}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Follow(ctx, fs, "Oracle_Server", Options{Debounce: 10 * time.Millisecond, Backoff: []time.Duration{time.Millisecond}})
	var got []Signal
	for len(got) < 3 {
		s, ok := recv(t, ch, 2*time.Second)
		if !ok {
			t.Fatalf("signals so far %+v", got)
		}
		got = append(got, s)
		if s.Changed {
			break
		}
	}
	last := got[len(got)-1]
	if !last.Changed || last.Host != "Oracle_Server" {
		t.Fatalf("got %+v", got)
	}
	sawDown := false
	for _, s := range got {
		if s.Down {
			sawDown = true
		}
	}
	if !sawDown {
		t.Fatalf("stream drop not reported: %+v", got)
	}
}

func TestFollowReportsDownOnStreamError(t *testing.T) {
	fs := &fakeStreamer{errs: []error{errors.New("ssh: connection refused")}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Follow(ctx, fs, "Oracle_Server", Options{Debounce: 10 * time.Millisecond, Backoff: []time.Duration{time.Hour}})
	s, ok := recv(t, ch, time.Second)
	if !ok || !s.Down || s.Err == nil {
		t.Fatalf("got %+v %v", s, ok)
	}
}

func TestFollowDebounces(t *testing.T) {
	ev := line(t, "status_changed.json")
	var five []byte
	for i := 0; i < 5; i++ {
		five = append(five, ev...)
	}
	fs := &fakeStreamer{streams: [][]byte{five}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Follow(ctx, fs, "", Options{Debounce: 80 * time.Millisecond, Backoff: []time.Duration{time.Hour}})
	changed := 0
	deadline := time.After(400 * time.Millisecond)
loop:
	for {
		select {
		case s := <-ch:
			if s.Changed {
				changed++
			}
		case <-deadline:
			break loop
		}
	}
	if changed != 1 {
		t.Fatalf("want 1 change signal, got %d", changed)
	}
}

func TestFollowClosesChannelOnCancel(t *testing.T) {
	fs := &fakeStreamer{}
	ctx, cancel := context.WithCancel(context.Background())
	ch := Follow(ctx, fs, "", Options{Backoff: []time.Duration{time.Hour}})
	cancel()
	deadline := time.After(time.Second)
	for {
		select {
		case _, open := <-ch:
			if !open {
				return
			}
		case <-deadline:
			t.Fatal("channel not closed after cancel: forwarders would leak")
		}
	}
}

// A host is followed with one stream (one SSH connection for a remote host),
// whatever its number of sessions.
func TestFollowOpensOneStreamPerHost(t *testing.T) {
	fs := &fakeStreamer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	Follow(ctx, fs, "Oracle_Server", Options{Backoff: []time.Duration{time.Hour}})
	time.Sleep(50 * time.Millisecond)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.calls != 1 {
		t.Fatalf("%d streams opened", fs.calls)
	}
}

func TestStreamArgsFollowWholeServer(t *testing.T) {
	if got := strings.Join(streamArgs("Oracle_Server"), " "); got != "-S Oracle_Server events --all --json" {
		t.Fatalf("args %q", got)
	}
	if got := strings.Join(streamArgs(""), " "); got != "events --all --json" {
		t.Fatalf("args %q", got)
	}
}
