// Package live follows Rex events and runs the alert hook.
package live

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"sync"
	"time"

	"rex-mission-control/internal/rexcli"
)

// Streamer opens one server's event stream (one JSON object per line).
type Streamer interface {
	Stream(ctx context.Context, host string) (io.ReadCloser, error)
}

// ExecStreamer runs `rex [-S host] events --all --json`: every event on the
// server, every session's included, over one connection.
type ExecStreamer struct{}

func streamArgs(host string) []string {
	args := []string{"events", "--all", "--json"}
	if host != "" {
		args = append([]string{"-S", host}, args...)
	}
	return args
}

func (ExecStreamer) Stream(ctx context.Context, host string) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, rexcli.RexPath(), streamArgs(host)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return procReader{out, cmd}, nil
}

type procReader struct {
	io.ReadCloser
	cmd *exec.Cmd
}

func (p procReader) Close() error {
	p.ReadCloser.Close()
	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
	return p.cmd.Wait()
}

// Signal tells the list what happened on a host. Changed asks for a
// re-collect; Down reports a dropped or failed stream (Err says why).
type Signal struct {
	Host    string
	Changed bool
	Down    bool
	Err     error
}

type Options struct {
	Debounce time.Duration   // default 150ms
	Backoff  []time.Duration // default 1s, 2s, 4s … 30s; the last value repeats
}

func (o *Options) defaults() {
	if o.Debounce == 0 {
		o.Debounce = 150 * time.Millisecond
	}
	if len(o.Backoff) == 0 {
		o.Backoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second}
	}
}

var relevantBlockEvents = map[string]bool{
	"program_status_changed": true,
	"program_status_removed": true,
	"title_changed":          true,
}

// IsRelevant reports whether an event line can change the list. Client
// connects and disconnects are not: every rex call makes them, including ours.
func IsRelevant(line []byte) bool {
	var ev struct {
		Type    string `json:"type"`
		Payload struct {
			Event struct {
				Type    string `json:"type"`
				Payload struct {
					Name string `json:"name"`
				} `json:"payload"`
			} `json:"event"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return false
	}
	if ev.Type == "session_created" || ev.Type == "session_destroyed" {
		return true
	}
	switch e := ev.Payload.Event; e.Type {
	case "block_created", "block_closed":
		return true
	case "block_event":
		return relevantBlockEvents[e.Payload.Name]
	}
	return false
}

// Follow watches one host with one event stream. It sends Changed (debounced)
// when something relevant happens and after each reconnect, and Down when the
// stream drops. It stops when ctx ends.
func Follow(ctx context.Context, s Streamer, host string, o Options) <-chan Signal {
	o.defaults()
	out := make(chan Signal, 16)
	poke := make(chan struct{}, 1)
	send := func(sig Signal) {
		select {
		case out <- sig:
		case <-ctx.Done():
		}
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		followHost(ctx, s, host, o, poke, send)
	}()

	wg.Add(1)
	go func() { // debouncer
		defer wg.Done()
		var timer <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-poke:
				if timer == nil {
					timer = time.After(o.Debounce)
				}
			case <-timer:
				timer = nil
				send(Signal{Host: host, Changed: true})
			}
		}
	}()
	// Close out once the follower and the debouncer have stopped, so a
	// reader ranging over it ends too. The follower stops only after its
	// stream's process is closed and waited for.
	go func() { wg.Wait(); close(out) }()
	return out
}

func followHost(ctx context.Context, s Streamer, host string, o Options, poke chan<- struct{}, send func(Signal)) {
	trigger := func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	}
	for attempt := 0; ctx.Err() == nil; attempt++ {
		rc, err := s.Stream(ctx, host)
		if err == nil {
			if attempt > 0 {
				trigger() // we may have missed changes while down
			}
			sc := bufio.NewScanner(rc)
			sc.Buffer(make([]byte, 64*1024), 1<<20)
			got := false
			for sc.Scan() {
				got = true
				if IsRelevant(sc.Bytes()) {
					trigger()
				}
			}
			rc.Close()
			if got {
				attempt = 0
			}
			err = sc.Err()
			if err == nil {
				err = io.EOF
			}
		}
		if ctx.Err() != nil {
			return
		}
		send(Signal{Host: host, Down: true, Err: err})
		wait := o.Backoff[min(attempt, len(o.Backoff)-1)]
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}
