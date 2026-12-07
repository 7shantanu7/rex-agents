package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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

func closedSource(context.Context) <-chan collect.HostResult {
	ch := make(chan collect.HostResult)
	close(ch)
	return ch
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	if reflect.ValueOf(cmd).Pointer() == reflect.ValueOf(tea.Quit).Pointer() {
		return true
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-got:
	case <-time.After(100 * time.Millisecond): // a command that waits (for the next result) is not a quit
		return false
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			if quits(c) {
				return true
			}
		}
		return false
	}
	_, ok := msg.(tea.QuitMsg)
	return ok
}

// Closing a pane in the Rex app keeps its program running (for undo). A list
// whose pane is gone exits instead of running on unseen.
func TestListExitsWhenItsPaneIsGone(t *testing.T) {
	a := NewApp(context.Background(), AppConfig{Source: closedSource, OwnPane: "block:ME"})
	a.Init()
	t.Cleanup(a.cancel)
	local := func(panes ...string) resultMsg { return resultMsg(collect.HostResult{Panes: panes}) }
	if _, cmd := a.Update(local("block:ME", "block:X")); quits(cmd) {
		t.Fatal("quit while its pane exists")
	}
	if _, cmd := a.Update(resultMsg(collect.HostResult{Host: "Oracle_Server", Panes: []string{"block:R"}})); quits(cmd) {
		t.Fatal("quit on a remote host's panes")
	}
	if _, cmd := a.Update(resultMsg(collect.HostResult{Err: errors.New("down")})); quits(cmd) {
		t.Fatal("quit on an error")
	}
	if _, cmd := a.Update(local("block:X")); !quits(cmd) {
		t.Fatal("kept running after its pane closed")
	}
}

// Turning blink off via r stops an active blink timer instead of letting the
// next tick flip blinkOff back on.
func TestBlinkStopsWhenDisabledByReload(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	a := newConfiguredApp(t, config.Default(), false)
	a.cfg.SettingsPath = p
	a.Update(host("", nil, model.Session{BlockID: "b", State: model.Blocked, Topic: "asks"}))
	if !a.blinking {
		t.Fatal("expected blinking while session needs you")
	}
	os.WriteFile(p, []byte("[list]\nblink = false\n"), 0o644)
	a.key("r")
	_, cmd := a.Update(blinkMsg{})
	if a.blinking || a.blinkOff || cmd != nil {
		t.Fatalf("still blinking after blink = false: blinking=%v off=%v cmd=%v", a.blinking, a.blinkOff, cmd != nil)
	}
}

// Pressing r pokes the hub leader and triggers a fresh CollectAll read.
func TestRRefreshesFromRex(t *testing.T) {
	const snap = `{"sessions":[{"session_id":"session:S","blocks":[{"block_id":"block:R","window_id":"window:W","flavor":"com.superlogical.terminal.shell","program_status":{"records":[{"id":"","state":"done","app":"claude-code","effective_app":"claude-code","updated_at":"2026-12-06T16:53:46-08:00"}]},"process":{"foreground":{"name":"claude","cwd":"/srv/api"}},"title":{"title":"Fresh topic"}}]}]}`
	f := &rexcli.FakeRunner{
		Responses: map[string][]byte{"hosts": []byte("LABEL\n")},
		Handler: func(args []string) ([]byte, error, bool) {
			if len(args) >= 1 && args[0] == "do" {
				return []byte(snap), nil, true
			}
			return nil, nil, false
		},
	}
	poked := false
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := NewApp(ctx, AppConfig{
		Source:    closedSource,
		Runner:    f,
		OnRefresh: func() { poked = true },
	})
	a.Init()
	cmd := a.key("r")
	if !poked {
		t.Fatal("OnRefresh not called")
	}
	if cmd == nil {
		t.Fatal("r returned nil cmd")
	}
	// Run the returned refresh command and feed its message back into Update.
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c != nil {
				if m, ok := c().(refreshMsg); ok {
					a.Update(m)
				}
			}
		}
	} else if m, ok := msg.(refreshMsg); ok {
		a.Update(m)
	}
	if len(a.sessions) != 1 || a.sessions[0].Topic != "Fresh topic" {
		t.Fatalf("sessions after refresh: %+v", a.sessions)
	}
}

func TestMouseWheelScrollsSelection(t *testing.T) {
	a, _ := newTestApp(t)
	a.Update(host("", nil,
		model.Session{BlockID: "a", State: model.Blocked, Topic: "one"},
		model.Session{BlockID: "b", State: model.Done, Topic: "two"},
	))
	a.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if a.cursor != 1 {
		t.Fatalf("wheel down cursor = %d, want 1", a.cursor)
	}
	a.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	if a.cursor != 0 {
		t.Fatalf("wheel up cursor = %d, want 0", a.cursor)
	}
}

func TestQuickTogglesIdleCompactAttention(t *testing.T) {
	a, _ := newTestApp(t)
	a.Update(host("", nil,
		model.Session{BlockID: "b", State: model.Blocked, Topic: "asks"},
		model.Session{BlockID: "w", State: model.Working, Topic: "runs"},
		model.Session{BlockID: "i", State: model.Idle, Topic: "rests"},
	))
	// 'i' hides idle sessions.
	a.key("i")
	if len(a.sessions) != 2 {
		t.Fatalf("after i: %+v", a.sessions)
	}
	// 'a' switches to attention-only (blocked, done, error).
	a.key("a")
	if len(a.sessions) != 1 || a.sessions[0].BlockID != "b" {
		t.Fatalf("after a: %+v", a.sessions)
	}
	if !strings.Contains(ansi.Strip(a.View()), "attention") {
		t.Fatalf("attention bar missing:\n%s", ansi.Strip(a.View()))
	}
	// 'a' again restores working.
	a.key("a")
	if len(a.sessions) != 2 {
		t.Fatalf("after second a: %+v", a.sessions)
	}
	// 'c' toggles compact.
	a.key("c")
	if !a.cfg.Settings.List.Compact {
		t.Fatal("c did not toggle compact")
	}
}

func TestIncrementalFilterAndEscBehavior(t *testing.T) {
	a := newConfiguredApp(t, config.Default(), true) // pick mode: esc normally quits
	a.Update(tea.WindowSizeMsg{Width: 40, Height: 20})
	a.Update(host("", nil,
		model.Session{BlockID: "a", State: model.Done, Project: "web", Topic: "Fix CSS"},
		model.Session{BlockID: "b", State: model.Done, Project: "api", Topic: "Add OAuth", Host: "Oracle_Server"},
	))
	a.key("/")
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("oracle")})
	if len(a.sessions) != 1 || a.sessions[0].BlockID != "b" {
		t.Fatalf("filtered sessions: %+v", a.sessions)
	}
	// Click mapping accounts for the filter bar row.
	v := strings.Split(ansi.Strip(a.View()), "\n")
	for y, l := range v {
		if strings.Contains(l, "Add OAuth") {
			if got := a.sessionAt(y); got != 0 {
				t.Fatalf("row %d mapped to %d with filter bar", y, got)
			}
		}
	}
	// Backspace edits filter; Esc clears filter without quitting pick mode.
	a.key("backspace")
	if a.filter != "oracl" {
		t.Fatalf("filter %q", a.filter)
	}
	if cmd := a.key("esc"); quits(cmd) || a.filtering || a.filter != "" || len(a.sessions) != 2 {
		t.Fatalf("esc in filter mode: quits=%v filtering=%v filter=%q n=%d", quits(cmd), a.filtering, a.filter, len(a.sessions))
	}
	// Second Esc (with no filter) closes picker.
	if cmd := a.key("esc"); !quits(cmd) {
		t.Fatal("esc should quit picker once filter is cleared")
	}
}

func TestInlinePeekCapturesAndFitsHeight(t *testing.T) {
	f := &rexcli.FakeRunner{
		Responses: map[string][]byte{
			"block capture -b block:A": []byte("\x1b[32mline 1\x1b[0m\nline 2\nAllow bash command?\n\n"),
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := NewApp(ctx, AppConfig{Source: closedSource, Runner: f})
	a.Init()
	a.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	a.Update(host("", nil, model.Session{BlockID: "block:A", State: model.Blocked, Project: "api", Topic: "Fix"}))

	cmd := a.key("p")
	if !a.peeking || cmd == nil {
		t.Fatalf("peek did not start: peeking=%v cmd=%v", a.peeking, cmd != nil)
	}
	a.Update(cmd())
	v := ansi.Strip(a.View())
	if !strings.Contains(v, "Allow bash command?") {
		t.Fatalf("peek output missing:\n%s", v)
	}
	if lines := strings.Split(v, "\n"); len(lines) > 12 {
		t.Fatalf("view exceeded height (%d > 12):\n%s", len(lines), v)
	}
	// Esc closes peek before quitting.
	a.key("esc")
	if a.peeking {
		t.Fatal("esc did not close peek")
	}
}

func TestKeyNJumpsToWaitingSession(t *testing.T) {
	a, _ := newTestApp(t)
	a.Update(host("", nil,
		model.Session{BlockID: "b1", State: model.Blocked, Topic: "first"},
		model.Session{BlockID: "d1", State: model.Done, Topic: "second"},
		model.Session{BlockID: "w1", State: model.Working, Topic: "third"},
	))
	a.moveTo(2) // on working
	cmd := a.key("n")
	if a.cursor != 0 || cmd == nil {
		t.Fatalf("n did not select blocked session: cursor=%d cmd=%v", a.cursor, cmd != nil)
	}
	// Pressing n again cycles to the next waiting session.
	a.key("n")
	if a.cursor != 1 {
		t.Fatalf("second n did not cycle to done session: cursor=%d", a.cursor)
	}
}

// A list that joins gets the leading list's last snapshot, taken before this
// list's pane existed. It must not exit until it has seen its pane once.
func TestListWaitsToSeeItsPaneBeforeExiting(t *testing.T) {
	a := NewApp(context.Background(), AppConfig{Source: quietSource, AlertPath: "/nonexistent", OwnPane: "block:ME"})
	t.Cleanup(a.cancel)
	if _, cmd := a.Update(resultMsg(collect.HostResult{Panes: []string{"block:X"}})); quits(cmd) {
		t.Fatal("quit on a snapshot older than its pane")
	}
	a.Update(resultMsg(collect.HostResult{Panes: []string{"block:ME", "block:X"}}))
	if _, cmd := a.Update(resultMsg(collect.HostResult{Panes: []string{"block:X"}})); !quits(cmd) {
		t.Fatal("kept running after its pane closed")
	}
}

// No line may fill the pane's last column: the renderer's clear-to-end-of-line
// after a full last line erases its final cell ("now" showed as "no").
func TestViewLeavesLastColumnFree(t *testing.T) {
	a, _ := newTestApp(t)
	a.Update(tea.WindowSizeMsg{Width: 27, Height: 20})
	a.Update(host("", nil,
		model.Session{BlockID: "a", State: model.Working, Topic: "Rex recommended settings", Project: "p", Since: time.Now()},
		model.Session{BlockID: "b", State: model.Done, Topic: "Terraform plan command", Project: "q", Since: time.Now().Add(-2 * time.Hour)}))
	a.key("c")
	for _, l := range strings.Split(a.View(), "\n") {
		if w := lipgloss.Width(l); w >= 27 {
			t.Fatalf("line fills the last column (%d): %q", w, ansi.Strip(l))
		}
	}
}
