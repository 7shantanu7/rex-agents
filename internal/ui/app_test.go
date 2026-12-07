package ui

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/live"
	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

type idleStreamer struct{}

func (idleStreamer) Stream(ctx context.Context, host string) (io.ReadCloser, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func newTestApp(t *testing.T) (*App, *rexcli.FakeRunner) {
	f := &rexcli.FakeRunner{}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := NewApp(ctx, AppConfig{Runner: f, Streamer: idleStreamer{}, Timeout: time.Second, AlertPath: "/nonexistent"})
	return a, f
}

func host(h string, ids []string, ss ...model.Session) hostMsg {
	return hostMsg(collect.HostResult{Host: h, SessionIDs: ids, Sessions: ss})
}

// Storing a result must not run rex: Update runs on the UI goroutine.
func TestStoreDoesNotCallRex(t *testing.T) {
	a, f := newTestApp(t)
	a.Update(host("", []string{"session:S"}, model.Session{BlockID: "b1", State: model.Working}))
	if len(f.Calls) != 0 {
		t.Fatalf("Update ran rex: %v", f.Calls)
	}
}

func TestOneCollectPerHostAtATime(t *testing.T) {
	a, _ := newTestApp(t)
	_, cmd1 := a.Update(sigMsg(live.Signal{Host: "h", Changed: true}))
	if cmd1 == nil || !a.collecting["h"] {
		t.Fatal("first change did not start a collect")
	}
	a.Update(sigMsg(live.Signal{Host: "h", Changed: true}))
	a.Update(sigMsg(live.Signal{Host: "h", Changed: true}))
	if !a.dirty["h"] {
		t.Fatal("changes during a collect were not remembered")
	}
	_, cmd := a.Update(host("h", nil))
	if cmd == nil || !a.collecting["h"] || a.dirty["h"] {
		t.Fatal("finished collect did not start exactly one follow-up")
	}
	_, cmd = a.Update(host("h", nil))
	if cmd != nil || a.collecting["h"] {
		t.Fatal("collect kept running with nothing new")
	}
}

func TestCursorFollowsSessionWhenRowsReorder(t *testing.T) {
	a, _ := newTestApp(t)
	x := model.Session{BlockID: "x", State: model.Working, Topic: "x"}
	y := model.Session{BlockID: "y", State: model.Working, Topic: "y", Project: "b"}
	a.Update(host("", nil, x, y))
	a.Update(tea.KeyMsg{Type: tea.KeyDown})
	if a.sessions[a.cursor].BlockID != "y" {
		t.Fatalf("cursor on %q", a.sessions[a.cursor].BlockID)
	}
	y.State = model.Blocked // y moves to the top
	a.Update(host("", nil, x, y))
	if a.sessions[a.cursor].BlockID != "y" {
		t.Fatalf("cursor moved to %q after reorder", a.sessions[a.cursor].BlockID)
	}
}

func TestViewFitsPaneHeightAndKeepsHeader(t *testing.T) {
	a, _ := newTestApp(t)
	var ss []model.Session
	for i := 0; i < 20; i++ {
		ss = append(ss, model.Session{BlockID: string(rune('a' + i)), State: model.Idle, Topic: "t"})
	}
	ss[19].State = model.Blocked
	a.Update(tea.WindowSizeMsg{Width: 40, Height: 6})
	a.Update(host("", nil, ss...))
	lines := strings.Split(a.View(), "\n")
	if len(lines) > 6 || !strings.Contains(ansi.Strip(lines[0]), "mission") || !strings.Contains(ansi.Strip(a.View()), "▲") {
		t.Fatalf("view %d lines:\n%s", len(lines), a.View())
	}
}

func TestHeaderFitsWidth(t *testing.T) {
	ss := []model.Session{{State: model.Blocked}, {State: model.Done}, {State: model.Working}, {State: model.Idle}, {State: model.Error}}
	if w := lipgloss.Width(Header(ss, 30)); w > 30 {
		t.Fatalf("header %d cells wide", w)
	}
}

func TestViewSaysLoadingBeforeFirstCollect(t *testing.T) {
	a, _ := newTestApp(t)
	if v := a.View(); !strings.Contains(v, "Loading") || strings.Contains(v, "No Claude Code sessions") {
		t.Fatalf("view before first collect:\n%s", v)
	}
	a.Update(allMsg(nil))
	if v := a.View(); strings.Contains(v, "Loading") {
		t.Fatalf("still loading after collect:\n%s", v)
	}
}

// A click anywhere on a card (either line) selects that session.
func TestClickOnCardSecondLineSelectsIt(t *testing.T) {
	a, _ := newTestApp(t)
	a.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	a.Update(host("", nil,
		model.Session{BlockID: "a", State: model.Blocked, Project: "web", Topic: "one"},
		model.Session{BlockID: "b", State: model.Idle, Project: "api", Topic: "two"}))
	lines := strings.Split(ansi.Strip(a.View()), "\n")
	y := -1
	for i, l := range lines {
		if strings.Contains(l, "two") {
			y = i
		}
	}
	a.Update(tea.MouseMsg{X: 3, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if a.cursor != 1 {
		t.Fatalf("cursor %d after click on line %d:\n%s", a.cursor, y, strings.Join(lines, "\n"))
	}
}

func TestHeaderShowsCountsCompactly(t *testing.T) {
	ss := []model.Session{{State: model.Blocked}, {State: model.Done}, {State: model.Done}}
	h := ansi.Strip(Header(ss, 30))
	if !strings.Contains(h, "mission") || !strings.Contains(h, "▲1") || !strings.Contains(h, "✔2") || strings.Contains(h, "needs you") {
		t.Fatalf("header %q", h)
	}
}

type countStreamer struct {
	mu    sync.Mutex
	hosts []string
}

func (c *countStreamer) Stream(ctx context.Context, host string) (io.ReadCloser, error) {
	c.mu.Lock()
	c.hosts = append(c.hosts, host)
	c.mu.Unlock()
	<-ctx.Done()
	return nil, ctx.Err()
}

// New or closed sessions don't restart the host's stream: it covers the
// whole server already.
func TestAppFollowsEachHostOnce(t *testing.T) {
	cs := &countStreamer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := NewApp(ctx, AppConfig{Runner: &rexcli.FakeRunner{}, Streamer: cs, Timeout: time.Second, AlertPath: "/nonexistent"})
	a.Update(host("Oracle_Server", []string{"session:A"}))
	a.Update(host("Oracle_Server", []string{"session:A", "session:B"}))
	a.Update(host("Oracle_Server", nil))
	time.Sleep(50 * time.Millisecond)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if len(cs.hosts) != 1 {
		t.Fatalf("streams opened: %v", cs.hosts)
	}
}

// The blink timer runs only while some session needs you.
func TestBlinkRunsOnlyWhileSomeoneNeedsYou(t *testing.T) {
	a, _ := newTestApp(t)
	_, cmd := a.Update(host("", nil, model.Session{BlockID: "d", State: model.Done, Topic: "x"}))
	if a.blinking {
		t.Fatal("blinking with nobody waiting")
	}
	_, cmd = a.Update(host("", nil, model.Session{BlockID: "b", State: model.Blocked, Topic: "x"}))
	if !a.blinking || cmd == nil {
		t.Fatal("not blinking while a session needs you")
	}
	a.Update(blinkMsg{})
	if !a.blinkOff {
		t.Fatal("blink did not toggle")
	}
	a.Update(host("", nil, model.Session{BlockID: "b", State: model.Done, Topic: "x"}))
	_, cmd = a.Update(blinkMsg{})
	if a.blinking || a.blinkOff || cmd != nil {
		t.Fatalf("still blinking after the wait ended: blinking=%v off=%v", a.blinking, a.blinkOff)
	}
}
