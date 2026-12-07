package ui

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/config"
	"rex-mission-control/internal/jump"
	"rex-mission-control/internal/live"
	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

// AppConfig is what `mission watch` needs.
type AppConfig struct {
	Runner       rexcli.Runner
	Streamer     live.Streamer
	Timeout      time.Duration
	Client       string // --client override for jumps
	Pick         bool   // exit after one jump
	AlertPath    string
	Settings     config.Config // zero value means the defaults
	SettingsPath string        // where r re-reads the settings from; "" never re-reads
}

type (
	allMsg   []collect.HostResult
	hostMsg  collect.HostResult
	sigMsg   live.Signal
	tickMsg  struct{}
	blinkMsg struct{}
	jumpMsg  struct{ err error }
)

// App is the Bubble Tea model behind `mission watch`.
type App struct {
	cfg      AppConfig
	ctx      context.Context
	results  map[string]collect.HostResult
	follows  map[string]bool // hosts whose events are being followed
	sigs     chan live.Signal
	alerter  *live.Alerter
	sessions []model.Session
	offline  map[string]error
	cursor   int
	selKey   string // the selected session; the cursor follows it when rows reorder
	loaded   bool   // the first full collect has finished
	width    int
	height   int
	status   string

	blinking bool // the blink timer is running: some session needs you
	blinkOff bool // the ▲ marks are hidden this phase

	collecting map[string]bool // a collect of this host is running
	dirty      map[string]bool // something changed on this host during that collect
	forwarders sync.WaitGroup
	cancel     context.CancelFunc
}

func NewApp(ctx context.Context, cfg AppConfig) *App {
	if cfg.Settings.List.RefreshSeconds == 0 { // not loaded: use the defaults
		cfg.Settings = config.Default()
	}
	ctx, cancel := context.WithCancel(ctx)
	return &App{
		cfg: cfg, ctx: ctx, cancel: cancel,
		collecting: map[string]bool{}, dirty: map[string]bool{},
		results: map[string]collect.HostResult{}, follows: map[string]bool{},
		sigs: make(chan live.Signal, 64), alerter: live.NewAlerter(cfg.AlertPath),
		offline: map[string]error{}, width: 80,
	}
}

func (a *App) Init() tea.Cmd {
	return tea.Batch(a.collectAll(), a.listen(), a.tick())
}

func (a *App) collectAll() tea.Cmd {
	return func() tea.Msg {
		return allMsg(collect.CollectAll(a.ctx, a.cfg.Runner, a.cfg.Timeout, a.cfg.Settings.KeepHost))
	}
}

func (a *App) collectHost(h string) tea.Cmd {
	return func() tea.Msg { return hostMsg(collect.CollectOne(a.ctx, a.cfg.Runner, h, a.cfg.Timeout)) }
}

// startCollect runs at most one collect per host: a change that arrives
// during one marks the host dirty, and one more collect follows it.
func (a *App) startCollect(h string) tea.Cmd {
	if a.collecting[h] {
		a.dirty[h] = true
		return nil
	}
	a.collecting[h], a.dirty[h] = true, false
	return a.collectHost(h)
}

func (a *App) listen() tea.Cmd {
	return func() tea.Msg {
		select {
		case s := <-a.sigs:
			return sigMsg(s)
		case <-a.ctx.Done():
			return nil
		}
	}
}

// blinkTick waits one blink phase (list.blink_ms).
func (a *App) blinkTick() tea.Cmd {
	return tea.Tick(a.cfg.Settings.BlinkEvery(), func(time.Time) tea.Msg { return blinkMsg{} })
}

func (a *App) needsYou() bool {
	for _, s := range a.sessions {
		if s.State == model.Blocked {
			return true
		}
	}
	return false
}

// startBlink starts the blink timer when a session needs you and it isn't
// running yet. The timer stops itself once nobody is waiting.
func (a *App) startBlink() tea.Cmd {
	if a.blinking || !a.cfg.Settings.List.Blink || !a.needsYou() {
		return nil
	}
	a.blinking = true
	return a.blinkTick()
}

func (a *App) tick() tea.Cmd {
	return tea.Tick(a.cfg.Settings.Refresh(), func(time.Time) tea.Msg { return tickMsg{} })
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
	case allMsg:
		a.loaded = true
		for _, r := range m {
			a.store(r)
		}
		a.rebuild()
		return a, a.startBlink()
	case hostMsg:
		a.loaded = true
		a.store(collect.HostResult(m))
		a.rebuild()
		a.collecting[m.Host] = false
		cmds := []tea.Cmd{a.startBlink()}
		if a.dirty[m.Host] {
			cmds = append(cmds, a.startCollect(m.Host))
		}
		return a, tea.Batch(cmds...)
	case blinkMsg:
		if !a.needsYou() {
			a.blinking, a.blinkOff = false, false
			return a, nil
		}
		a.blinkOff = !a.blinkOff
		return a, a.blinkTick()
	case sigMsg:
		cmds := []tea.Cmd{a.listen()}
		if m.Down {
			a.offline[hostLabel(m.Host)] = m.Err
		}
		if m.Changed {
			cmds = append(cmds, a.startCollect(m.Host))
		}
		return a, tea.Batch(cmds...)
	case tickMsg:
		return a, tea.Batch(a.collectAll(), a.tick())
	case jumpMsg:
		if m.err != nil {
			a.status = firstLine(m.err.Error())
		} else if a.cfg.Pick {
			return a, tea.Quit
		}
	case tea.KeyMsg:
		return a, a.key(m.String())
	case tea.MouseMsg:
		if m.Action == tea.MouseActionPress && m.Button == tea.MouseButtonLeft {
			if i := a.sessionAt(m.Y); i >= 0 {
				a.moveTo(i)
				return a, a.jumpTo(i)
			}
		}
	}
	return a, nil
}

func (a *App) key(k string) tea.Cmd {
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "esc": // easy to hit by accident: closes the picker, but the docked list only when asked
		if a.cfg.Pick || a.cfg.Settings.List.EscQuits {
			return tea.Quit
		}
	case "up", "k":
		a.moveTo(a.cursor - 1)
	case "down", "j":
		a.moveTo(a.cursor + 1)
	case "enter":
		return a.jumpTo(a.cursor)
	case "r":
		a.reloadSettings()
		return tea.Batch(a.collectAll(), a.startBlink())
	default:
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			return a.jumpTo(int(k[0] - '1'))
		}
	}
	return nil
}

func (a *App) jumpTo(i int) tea.Cmd {
	if i < 0 || i >= len(a.sessions) {
		return nil
	}
	s := a.sessions[i]
	a.status = ""
	return func() tea.Msg { return jumpMsg{jump.Go(a.ctx, a.cfg.Runner, s, a.cfg.Client)} }
}

// store keeps a host's result and starts following the host's events the
// first time it is seen. One stream covers every session on the host, so new
// or closed sessions need no restart. It runs no rex commands itself.
func (a *App) store(r collect.HostResult) {
	a.results[r.Host] = r
	if r.Err != nil {
		a.offline[hostLabel(r.Host)] = r.Err
	} else {
		delete(a.offline, hostLabel(r.Host))
	}
	if a.follows[r.Host] {
		return
	}
	a.follows[r.Host] = true
	ch := live.Follow(a.ctx, a.cfg.Streamer, r.Host, live.Options{})
	a.forwarders.Add(1)
	go func() {
		defer a.forwarders.Done()
		for s := range ch { // ends when Follow closes ch after a.ctx is cancelled
			select {
			case a.sigs <- s:
			case <-a.ctx.Done():
			}
		}
	}()
}

// Shutdown stops every event follower and waits (up to 3s) for their rex
// processes to exit, so quitting leaves nothing running.
func (a *App) Shutdown() {
	a.cancel()
	done := make(chan struct{})
	go func() { a.forwarders.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (a *App) moveTo(i int) {
	if len(a.sessions) == 0 {
		return
	}
	a.cursor = min(max(i, 0), len(a.sessions)-1)
	a.selKey = Key(a.sessions[a.cursor])
}

func (a *App) rebuild() {
	var all []collect.HostResult
	for _, r := range a.results {
		all = append(all, r)
	}
	a.sessions = collect.Flatten(all)
	a.alerter.Observe(a.sessions) // alerts still fire for sessions the list hides
	if !a.cfg.Settings.List.ShowIdle {
		shown := a.sessions[:0]
		for _, s := range a.sessions {
			if s.State != model.Idle {
				shown = append(shown, s)
			}
		}
		a.sessions = shown
	}
	for i, s := range a.sessions {
		if Key(s) == a.selKey {
			a.cursor = i
			return
		}
	}
	a.moveTo(a.cursor) // the selected session is gone: stay on the same row
}

// headerRows is how many lines sit above the list: the title and the rule.
const headerRows = 2

// sessionAt maps a screen row to the index of the session drawn there, or -1.
func (a *App) sessionAt(y int) int {
	_, idx := RenderLinesOpts(a.sessions, a.offline, a.width, a.cursor, a.listOpts())
	row := y - headerRows
	if row < 0 || row >= len(idx) || idx[row] == "" {
		return -1
	}
	for i, s := range a.sessions {
		if Key(s) == idx[row] {
			return i
		}
	}
	return -1
}

// reloadSettings re-reads the settings file. A file that can't be used
// keeps the settings in use and says why in the status line.
func (a *App) reloadSettings() {
	if a.cfg.SettingsPath == "" {
		return
	}
	c, err := config.Load(a.cfg.SettingsPath)
	if err != nil {
		p := a.cfg.SettingsPath
		a.status = strings.ReplaceAll(err.Error(), p, filepath.Base(p))
		return
	}
	a.status = ""
	a.cfg.Settings = c
	ApplyColors(c.Colors)
	if !c.List.Blink {
		a.blinkOff = false
	}
}

func (a *App) listOpts() ListOpts {
	l := a.cfg.Settings.List
	return ListOpts{BlinkOff: a.blinkOff, HideAge: !l.ShowAge, HideProject: !l.ShowProject, Compact: l.Compact}
}

func (a *App) View() string {
	head := []string{HeaderOpts(a.sessions, a.width, a.cfg.Settings.List.Title, a.blinkOff), Rule(a.width)}
	opts := a.listOpts()
	if !a.loaded {
		return strings.Join(append(head, dim.Render(runewidthTruncate("  Loading…", a.width))), "\n")
	}
	lines, _ := RenderLinesOpts(a.sessions, a.offline, a.width, a.cursor, opts)
	if a.status != "" {
		lines = append(lines, "")
		for _, l := range wrap(a.status, a.width-2) {
			lines = append(lines, dim.Render("  "+l))
		}
	}
	// Keep the header and the top rows (needs you comes first); drop the rest.
	if room := a.height - headerRows; a.height > 0 && len(lines) > room {
		lines = lines[:max(room, 0)]
	}
	return strings.Join(append(head, lines...), "\n")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// wrap breaks s into lines at most width cells wide, at spaces when it can.
func wrap(s string, width int) []string {
	width = max(width, 4)
	var out []string
	line := ""
	for _, word := range strings.Fields(strings.ReplaceAll(s, "\n", " ")) {
		for runewidth.StringWidth(word) > width { // a word longer than a line
			if line != "" {
				out, line = append(out, line), ""
			}
			head := runewidth.Truncate(word, width, "")
			out, word = append(out, head), word[len(head):]
		}
		switch {
		case line == "":
			line = word
		case runewidth.StringWidth(line)+1+runewidth.StringWidth(word) <= width:
			line += " " + word
		default:
			out, line = append(out, line), word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
