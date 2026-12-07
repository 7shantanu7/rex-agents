// Package live keeps the list current: one feed per host, and the alert hook.
package live

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/rexcli"
)

// Streamer starts a host's feed and returns its output: one JSON snapshot
// per line, plus any status lines rex prints.
type Streamer interface {
	Stream(ctx context.Context, host string) (io.ReadCloser, error)
}

// ExecStreamer runs the feed script with `rex [-S host] do -e FEED --all`.
type ExecStreamer struct {
	RefreshSeconds int // safety-net re-read interval; <= 0 uses 30s
}

func (e ExecStreamer) Stream(ctx context.Context, host string) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, rexcli.RexPath(), rexcli.FeedArgsEvery(host, e.RefreshSeconds)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &procReader{ReadCloser: out, cmd: cmd, stderr: &stderr}, nil
}

type procReader struct {
	io.ReadCloser
	cmd    *exec.Cmd
	stderr *bytes.Buffer
}

// Close stops rex and waits for it. When rex had already exited with an
// error, the error says why, from what rex printed.
func (p *procReader) Close() error {
	p.ReadCloser.Close()
	if p.cmd.ProcessState == nil && p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
	err := p.cmd.Wait()
	if msg := bytes.TrimSpace(p.stderr.Bytes()); err != nil && len(msg) > 0 {
		return fmt.Errorf("%s", bytes.TrimPrefix(msg, []byte("Error: ")))
	}
	return err
}

type Options struct {
	Backoff []time.Duration // waits between reconnects; default 1s, 2s, 4s … 30s, the last repeating
}

func (o *Options) defaults() {
	if len(o.Backoff) == 0 {
		o.Backoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second}
	}
}

// Feed follows one host. It sends the host's result for every snapshot the
// feed prints, and a result with Err when the feed can't start, fails, or
// drops; then it reconnects with backoff. The channel closes once ctx ends
// and the rex process has been stopped.
func Feed(ctx context.Context, s Streamer, host string, o Options) <-chan collect.HostResult {
	o.defaults()
	out := make(chan collect.HostResult, 4)
	send := func(r collect.HostResult) bool {
		select {
		case out <- r:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		defer close(out)
		for attempt := 0; ctx.Err() == nil; attempt++ {
			err := follow(ctx, s, host, func(r collect.HostResult) {
				if r.Err == nil {
					attempt = 0
				}
				send(r)
			})
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				err = fmt.Errorf("connection to rex ended")
			}
			if !send(collect.HostResult{Host: host, Err: err}) {
				return
			}
			select {
			case <-time.After(o.Backoff[min(attempt, len(o.Backoff)-1)]):
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// follow runs one connection of the feed until it ends.
func follow(ctx context.Context, s Streamer, host string, each func(collect.HostResult)) error {
	rc, err := s.Stream(ctx, host)
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue // rex's own status lines, like "listening: …"
		}
		snap, err := rexcli.ParseSnapshot(line)
		if err != nil {
			each(collect.HostResult{Host: host, Err: err})
			continue
		}
		each(collect.FromSnapshot(host, snap))
	}
	scanErr := sc.Err()
	closeErr := rc.Close()
	if scanErr != nil {
		return scanErr
	}
	return closeErr
}
