// Package hub lets every list on a Mac share one set of feeds. The first list
// to start listens on a local socket and runs the feeds (it leads); later
// lists, including the picker, connect and receive the same results (they
// follow). When the leading list closes, a follower takes over.
//
// One rex process per host serves every open list, instead of one per list.
package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/model"
)

// Lead runs the feeds and sends every host result until ctx ends.
type Lead func(ctx context.Context) <-chan collect.HostResult

// Path is the socket the lists share, private to this user.
func Path() string {
	return filepath.Join(os.TempDir(), "rex-mission-control-"+strconv.Itoa(os.Getuid())+".sock")
}

// wire is a host result on the socket, one JSON object per line.
type wire struct {
	Host       string          `json:"host"`
	Sessions   []model.Session `json:"sessions,omitempty"`
	SessionIDs []string        `json:"session_ids,omitempty"`
	Panes      []string        `json:"panes,omitempty"`
	Err        string          `json:"err,omitempty"`
}

func toWire(r collect.HostResult) wire {
	w := wire{Host: r.Host, Sessions: r.Sessions, SessionIDs: r.SessionIDs, Panes: r.Panes}
	if r.Err != nil {
		w.Err = r.Err.Error()
	}
	return w
}

func (w wire) result() collect.HostResult {
	r := collect.HostResult{Host: w.Host, Sessions: w.Sessions, SessionIDs: w.SessionIDs, Panes: w.Panes}
	if w.Err != "" {
		r.Err = errors.New(w.Err)
	}
	return r
}

// Start returns every host result, whether this list leads or follows. The
// channel closes when ctx ends.
func Start(ctx context.Context, path string, lead Lead) <-chan collect.HostResult {
	out, _ := Connect(ctx, path, lead, nil)
	return out
}

// Connect is Start with a refresh callback: calling the returned refresh
// function notifies whichever list is currently leading (directly if this list
// leads, or over the socket if it follows) to invoke onRefresh.
func Connect(ctx context.Context, path string, lead Lead, onRefresh func()) (<-chan collect.HostResult, func()) {
	out := make(chan collect.HostResult, 16)
	var mu sync.Mutex
	var followConn net.Conn
	leading := false

	refresh := func() {
		mu.Lock()
		isLead, conn := leading, followConn
		mu.Unlock()
		if isLead {
			if onRefresh != nil {
				onRefresh()
			}
			return
		}
		if conn != nil {
			conn.Write([]byte("refresh\n"))
		}
	}

	go func() {
		defer close(out)
		for ctx.Err() == nil {
			if ln, err := net.Listen("unix", path); err == nil {
				os.Chmod(path, 0o600)
				mu.Lock()
				leading = true
				followConn = nil
				mu.Unlock()
				runLeader(ctx, ln, lead, onRefresh, out)
				return
			}
			if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
				mu.Lock()
				leading = false
				followConn = conn
				mu.Unlock()
				runFollower(ctx, conn, out)
				mu.Lock()
				if followConn == conn {
					followConn = nil
				}
				mu.Unlock()
				// The leader went away: wait a moment, so the followers
				// don't all race for the socket at once, then try to lead.
				select {
				case <-time.After(time.Duration(rand.IntN(50)) * time.Millisecond):
				case <-ctx.Done():
				}
				continue
			}
			// The file is there but nobody answers: a list crashed. Clear it.
			os.Remove(path)
		}
	}()
	return out, refresh
}

type follower struct {
	conn  net.Conn
	lines chan []byte
}

func runLeader(ctx context.Context, ln net.Listener, lead Lead, onRefresh func(), out chan<- collect.HostResult) {
	defer ln.Close()
	results := lead(ctx)
	// On the way out, wait for the feeds to stop (their channel closes once
	// their rex processes have exited).
	defer func() {
		for range results {
		}
	}()
	joined := make(chan net.Conn)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return // closed
			}
			select {
			case joined <- c:
			case <-ctx.Done():
				c.Close()
				return
			}
		}
	}()

	latest := map[string][]byte{}
	var order []string // hosts in the order first seen, so a follower gets them in that order
	followers := map[*follower]bool{}
	left := make(chan *follower, 8)
	drop := func(f *follower) {
		if followers[f] {
			delete(followers, f)
			close(f.lines)
		}
	}
	defer func() {
		for f := range followers {
			drop(f)
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case r, ok := <-results:
			if !ok {
				return
			}
			line, err := json.Marshal(toWire(r))
			if err != nil {
				continue
			}
			line = append(line, '\n')
			if _, seen := latest[r.Host]; !seen {
				order = append(order, r.Host)
			}
			latest[r.Host] = line
			for f := range followers {
				select {
				case f.lines <- line:
				default:
					f.conn.Close() // too slow to keep up: it reconnects and catches up
					drop(f)
				}
			}
			select {
			case out <- r:
			case <-ctx.Done():
				return
			}
		case c := <-joined:
			f := &follower{conn: c, lines: make(chan []byte, max(64, len(order)))}
			for _, h := range order {
				f.lines <- latest[h]
			}
			followers[f] = true
			go serve(f, onRefresh, left)
		case f := <-left:
			drop(f)
		}
	}
}

// serve writes lines to one follower until its channel closes or it hangs up.
func serve(f *follower, onRefresh func(), left chan<- *follower) {
	defer f.conn.Close()
	go func() { // a follower may send "refresh\n"; EOF means it hung up
		sc := bufio.NewScanner(f.conn)
		for sc.Scan() {
			if sc.Text() == "refresh" && onRefresh != nil {
				onRefresh()
			}
		}
		f.conn.Close()
	}()
	for line := range f.lines {
		f.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err := f.conn.Write(line); err != nil {
			left <- f
			for range f.lines { // drain until the leader drops us
			}
			return
		}
	}
}

func runFollower(ctx context.Context, conn net.Conn, out chan<- collect.HostResult) {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		var w wire
		if json.Unmarshal(sc.Bytes(), &w) != nil {
			continue
		}
		select {
		case out <- w.result():
		case <-ctx.Done():
			return
		}
	}
}
