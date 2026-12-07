package live

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"rex-mission-control/internal/collect"
)

const snapLine = `{"sessions":[{"session_id":"session:S","blocks":[{"block_id":"block:C","window_id":"window:W","flavor":"com.superlogical.terminal.shell","program_status":{"records":[{"id":"","state":"done","app":"claude-code","effective_app":"claude-code","updated_at":"2026-12-06T16:53:46-08:00"}]},"process":{"foreground":{"name":"claude.exe","cwd":"/srv/api"}},"title":{"title":"Fix login"}}]}]}`

// fakeStreamer returns the queued streams in order; once they run out it
// blocks until ctx ends.
type fakeStreamer struct {
	mu      sync.Mutex
	streams []string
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
		return io.NopCloser(bytes.NewReader([]byte(f.streams[i]))), nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func recv(t *testing.T, ch <-chan collect.HostResult) collect.HostResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("no update")
	}
	return collect.HostResult{}
}

var fast = Options{Backoff: []time.Duration{time.Millisecond}}

func TestFeedSendsEachSnapshotAndSkipsOtherLines(t *testing.T) {
	fs := &fakeStreamer{streams: []string{"listening: 7 handlers, every session; Ctrl-C to stop\n" + snapLine + "\n"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := recv(t, Feed(ctx, fs, "Oracle_Server", fast))
	if r.Err != nil || r.Host != "Oracle_Server" || len(r.Sessions) != 1 || r.Sessions[0].Topic != "Fix login" ||
		r.Sessions[0].Project != "api" || r.Sessions[0].Host != "Oracle_Server" {
		t.Fatalf("got %+v", r)
	}
}

func TestFeedReportsDropAndReconnects(t *testing.T) {
	fs := &fakeStreamer{streams: []string{"", snapLine + "\n"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Feed(ctx, fs, "", fast)
	if r := recv(t, ch); r.Err == nil {
		t.Fatalf("drop not reported: %+v", r)
	}
	if r := recv(t, ch); r.Err != nil || len(r.Sessions) != 1 {
		t.Fatalf("after reconnect: %+v", r)
	}
}

func TestFeedReportsStartFailure(t *testing.T) {
	fs := &fakeStreamer{errs: []error{errors.New("ssh: connection refused")}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := recv(t, Feed(ctx, fs, "Oracle_Server", Options{Backoff: []time.Duration{time.Hour}}))
	if r.Err == nil || !strings.Contains(r.Err.Error(), "refused") {
		t.Fatalf("got %+v", r)
	}
}

func TestFeedScriptErrorMarksHost(t *testing.T) {
	fs := &fakeStreamer{streams: []string{`{"error":"stream is not attached"}` + "\n"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if r := recv(t, Feed(ctx, fs, "", Options{Backoff: []time.Duration{time.Hour}})); r.Err == nil {
		t.Fatalf("got %+v", r)
	}
}

func TestFeedClosesChannelOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := Feed(ctx, &fakeStreamer{}, "", Options{Backoff: []time.Duration{time.Hour}})
	cancel()
	deadline := time.After(time.Second)
	for {
		select {
		case _, open := <-ch:
			if !open {
				return
			}
		case <-deadline:
			t.Fatal("channel not closed after cancel")
		}
	}
}

// One feed per host: one rex process (one SSH connection for a remote host).
func TestFeedOpensOneStream(t *testing.T) {
	fs := &fakeStreamer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	Feed(ctx, fs, "Oracle_Server", Options{Backoff: []time.Duration{time.Hour}})
	time.Sleep(50 * time.Millisecond)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.calls != 1 {
		t.Fatalf("%d streams", fs.calls)
	}
}

type io_ReadCloser = io.ReadCloser

// blockingReader returns body, then blocks until ctx ends, like a live feed.
func blockingReader(ctx context.Context, body string) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(body))
		<-ctx.Done()
		pw.Close()
	}()
	return pr
}
