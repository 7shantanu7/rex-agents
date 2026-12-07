package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/config"
	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

// quietSource sends nothing until ctx ends; tests feed results with Update.
func quietSource(ctx context.Context) <-chan collect.HostResult {
	ch := make(chan collect.HostResult)
	go func() { <-ctx.Done(); close(ch) }()
	return ch
}

func newTestApp(t *testing.T) (*App, *rexcli.FakeRunner) {
	f := &rexcli.FakeRunner{}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := NewApp(ctx, AppConfig{Source: quietSource, Runner: f, AlertPath: "/nonexistent"})
	return a, f
}

func host(h string, ids []string, ss ...model.Session) resultMsg {
	return resultMsg(collect.HostResult{Host: h, SessionIDs: ids, Sessions: ss})
}

// Storing a result must not run rex: Update runs on the UI goroutine.
func TestStoreDoesNotCallRex(t *testing.T) {
	a, f := newTestApp(t)
	a.Update(host("", []string{"session:S"}, model.Session{BlockID: "b1", State: model.Working}))
	if len(f.Calls) != 0 {
		t.Fatalf("Update ran rex: %v", f.Calls)
	}
}

// A host that fails shows as offline and its old sessions go; when it comes
// back, the offline line goes.
func TestHostErrorThenRecovery(t *testing.T) {
	a, _ := newTestApp(t)
	a.Update(host("Oracle_Server", nil, model.Session{Host: "Oracle_Server", BlockID: "r", State: model.Done, Topic: "x"}))
	a.Update(resultMsg(collect.HostResult{Host: "Oracle_Server", Err: errors.New("ssh: refused")}))
	if len(a.sessions) != 0 || a.offline["Oracle_Server"] == nil {
		t.Fatalf("sessions %+v offline %v", a.sessions, a.offline)
	}
	a.Update(host("Oracle_Server", nil, model.Session{Host: "Oracle_Server", BlockID: "r", State: model.Done, Topic: "x"}))
	if len(a.sessions) != 1 || len(a.offline) != 0 {
		t.Fatalf("sessions %+v offline %v", a.sessions, a.offline)
	}
}

// A host the settings skip is neither listed nor shown as offline.
func TestSkippedHostIsHidden(t *testing.T) {
	c := config.Default()
	c.Hosts.Skip = []string{"Lab"}
	a := newConfiguredApp(t, c, false)
	a.Update(host("Lab", nil, model.Session{Host: "Lab", BlockID: "l", State: model.Done}))
	a.Update(resultMsg(collect.HostResult{Host: "Lab", Err: errors.New("down")}))
	if len(a.sessions) != 0 || len(a.offline) != 0 {
		t.Fatalf("sessions %+v offline %v", a.sessions, a.offline)
	}
}

// Quitting stops the source and waits for it.
func TestShutdownStopsSource(t *testing.T) {
	stopped := make(chan struct{})
	src := func(ctx context.Context) <-chan collect.HostResult {
		ch := make(chan collect.HostResult)
		go func() { <-ctx.Done(); close(stopped); close(ch) }()
		return ch
	}
	a := NewApp(context.Background(), AppConfig{Source: src, AlertPath: "/nonexistent"})
	a.Init()
	done := make(chan struct{})
	go func() { a.Shutdown(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Shutdown hung")
	}
	select {
	case <-stopped:
	default:
		t.Fatal("source not stopped")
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
	if len(lines) > 6 || !strings.Contains(ansi.Strip(lines[0]), "agents") || !strings.Contains(ansi.Strip(a.View()), "▲") {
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
	a.Update(host("", nil))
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
	if !strings.Contains(h, "agents") || strings.Contains(h, "mission") || !strings.Contains(h, "▲1") || !strings.Contains(h, "✔2") || strings.Contains(h, "needs you") {
		t.Fatalf("header %q", h)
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

func newConfiguredApp(t *testing.T, c config.Config, pick bool) *App {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return NewApp(ctx, AppConfig{Source: quietSource, Runner: &rexcli.FakeRunner{},
		AlertPath: "/nonexistent", Pick: pick, Settings: c})
}

// Esc must not close the docked list by accident, unless asked to.
func TestEscQuitsOnlyWhenSetOrPicking(t *testing.T) {
	c := config.Default()
	if cmd := newConfiguredApp(t, c, false).key("esc"); cmd != nil {
		t.Fatal("esc closed the docked list")
	}
	if cmd := newConfiguredApp(t, c, true).key("esc"); cmd == nil {
		t.Fatal("esc did not close the picker")
	}
	c.List.EscQuits = true
	if cmd := newConfiguredApp(t, c, false).key("esc"); cmd == nil {
		t.Fatal("esc_quits = true ignored")
	}
	if cmd := newConfiguredApp(t, config.Default(), false).key("q"); cmd == nil {
		t.Fatal("q must always quit")
	}
}

func TestHideIdleSessions(t *testing.T) {
	c := config.Default()
	c.List.ShowIdle = false
	a := newConfiguredApp(t, c, false)
	a.Update(host("", nil, model.Session{BlockID: "i", State: model.Idle, Topic: "rest"}, model.Session{BlockID: "d", State: model.Done, Topic: "fin"}))
	if len(a.sessions) != 1 || a.sessions[0].BlockID != "d" {
		t.Fatalf("sessions %+v", a.sessions)
	}
}

func TestBlinkOffInSettings(t *testing.T) {
	c := config.Default()
	c.List.Blink = false
	a := newConfiguredApp(t, c, false)
	a.Update(host("", nil, model.Session{BlockID: "b", State: model.Blocked, Topic: "x"}))
	if a.blinking {
		t.Fatal("blinking with blink = false")
	}
}

// r re-reads the settings file, so edits apply without restarting the list.
func TestRReloadsSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	a := newConfiguredApp(t, config.Default(), false)
	a.cfg.SettingsPath = p
	os.WriteFile(p, []byte("[list]\ncompact = true\n"), 0o644)
	a.key("r")
	if !a.cfg.Settings.List.Compact {
		t.Fatal("settings not reloaded")
	}
	os.WriteFile(p, []byte("[list]\ncompact = maybe\n"), 0o644)
	a.key("r")
	if !a.cfg.Settings.List.Compact || !strings.Contains(a.status, "config.toml") {
		t.Fatalf("a bad edit should keep the last good settings and say why: %+v %q", a.cfg.Settings.List, a.status)
	}
}

// A long status (a bad settings file) wraps instead of being cut off.
func TestLongStatusWraps(t *testing.T) {
	a := newConfiguredApp(t, config.Default(), false)
	a.Update(tea.WindowSizeMsg{Width: 24, Height: 30})
	a.Update(host("", nil))
	a.status = "config.toml: toml: line 8 (last key \"list.compact\"): expected value but found \"maybe\" instead"
	v := ansi.Strip(a.View())
	if !strings.Contains(v, "maybe") {
		t.Fatalf("status cut off:\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if lipgloss.Width(l) > 24 {
			t.Fatalf("line too wide: %q", l)
		}
	}
}

func TestReloadErrorNamesFileNotFolder(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("[list]\ncompact = maybe\n"), 0o644)
	a := newConfiguredApp(t, config.Default(), false)
	a.cfg.SettingsPath = p
	a.key("r")
	if strings.Contains(a.status, filepath.Dir(p)) || !strings.HasPrefix(a.status, "config.toml") {
		t.Fatalf("status %q", a.status)
	}
}

// list.title names the header; empty leaves only the counts.
func TestHeaderTitleSetting(t *testing.T) {
	ss := []model.Session{{State: model.Done}}
	if h := ansi.Strip(HeaderOpts(ss, 30, "claude", false)); !strings.HasPrefix(h, " claude") || !strings.Contains(h, "✔1") {
		t.Fatalf("header %q", h)
	}
	if h := ansi.Strip(HeaderOpts(ss, 30, "", false)); strings.TrimSpace(h) != "✔1" {
		t.Fatalf("empty title header %q", h)
	}
	c := config.Default()
	c.List.Title = "ops"
	a := newConfiguredApp(t, c, false)
	a.Update(host("", nil))
	if v := ansi.Strip(a.View()); !strings.HasPrefix(v, " ops") {
		t.Fatalf("view %q", v)
	}
}

// With more sessions than fit, moving down keeps the selected card in view.
func TestListScrollsToSelection(t *testing.T) {
	a, _ := newTestApp(t)
	var ss []model.Session
	for i := 0; i < 12; i++ {
		ss = append(ss, model.Session{BlockID: fmt.Sprintf("b%02d", i), State: model.Done, Topic: fmt.Sprintf("topic-%02d", i), Project: "p"})
	}
	a.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	a.Update(host("", nil, ss...))
	for i := 0; i < 9; i++ {
		a.key("down")
	}
	v := ansi.Strip(a.View())
	if len(strings.Split(v, "\n")) > 10 || !strings.Contains(v, a.sessions[9].Topic) || !strings.Contains(v, "▌") {
		t.Fatalf("selection out of view:\n%s", v)
	}
	// Clicks still map to the card drawn on that row.
	lines := strings.Split(v, "\n")
	for y, l := range lines {
		if strings.Contains(l, a.sessions[8].Topic) {
			if got := a.sessionAt(y); got != 8 {
				t.Fatalf("row %d maps to %d", y, got)
			}
		}
	}
}
