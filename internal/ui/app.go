package ui

import (
	"context"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/jump"
	"rex-mission-control/internal/live"
	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

// AppConfig is what `mission watch` needs.
type AppConfig struct {
	Runner    rexcli.Runner
	Streamer  live.Streamer
	Timeout   time.Duration
	Client    string // --client override for jumps
	Pick      bool   // exit after one jump
	AlertPath string
	Refresh   time.Duration // safety re-collect, default 30s
}

type (
	allMsg   []collect.HostResult
	hostMsg  collect.HostResult
	sigMsg   live.Signal
	tickMsg  struct{}
	jumpMsg  struct{ err error }
	followed struct {
		cancel   context.CancelFunc
		sessions string
	}
)

// App is the Bubble Tea model behind `mission watch`.
type App struct {
	cfg      AppConfig
	ctx      context.Context
	results  map[string]collect.HostResult
	follows  map[string]followed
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

	collecting map[string]bool // a collect of this host is running
	dirty      map[string]bool // something changed on this host during that collect
	forwarders sync.WaitGroup
	cancel     context.CancelFunc
}

func NewApp(ctx context.Context, cfg AppConfig) *App {
	if cfg.Refresh == 0 {
		cfg.Refresh = 30 * time.Second
	}
	ctx, cancel := context.WithCancel(ctx)
	return &App{
		cfg: cfg, ctx: ctx, cancel: cancel,
		collecting: map[string]bool{}, dirty: map[string]bool{},
		results: map[string]collect.HostResult{}, follows: map[string]followed{},
		sigs: make(chan live.Signal, 64), alerter: live.NewAlerter(cfg.AlertPath),
		offline: map[string]error{}, width: 80,
	}
}

func (a *App) Init() tea.Cmd {
	return tea.Batch(a.collectAll(), a.listen(), a.tick())
}

func (a *App) collectAll() tea.Cmd {
	return func() tea.Msg { return allMsg(collect.CollectAll(a.ctx, a.cfg.Runner, a.cfg.Timeout)) }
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

func (a *App) tick() tea.Cmd {
	return tea.Tick(a.cfg.Refresh, func(time.Time) tea.Msg { return tickMsg{} })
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
	case hostMsg:
		a.loaded = true
		a.store(collect.HostResult(m))
		a.rebuild()
		a.collecting[m.Host] = false
		if a.dirty[m.Host] {
			return a, a.startCollect(m.Host)
		}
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
	case "q", "ctrl+c", "esc":
		return tea.Quit
	case "up", "k":
		a.moveTo(a.cursor - 1)
	case "down", "j":
		a.moveTo(a.cursor + 1)
	case "enter":
		return a.jumpTo(a.cursor)
	case "r":
		return a.collectAll()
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

// store keeps a host's result and (re)starts its event followers when the
// set of Rex sessions on that host changed. It runs no rex commands itself.
func (a *App) store(r collect.HostResult) {
	a.results[r.Host] = r
	if r.Err != nil {
		a.offline[hostLabel(r.Host)] = r.Err
		return
	}
	delete(a.offline, hostLabel(r.Host))
	key := strings.Join(r.SessionIDs, ",")
	if f, ok := a.follows[r.Host]; ok && f.sessions == key {
		return
	}
	if f, ok := a.follows[r.Host]; ok {
		f.cancel()
	}
	if len(r.SessionIDs) == 0 {
		delete(a.follows, r.Host)
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.follows[r.Host] = followed{cancel, key}
	ch := live.Follow(ctx, a.cfg.Streamer, r.Host, r.SessionIDs, live.Options{})
	a.forwarders.Add(1)
	go func() {
		defer a.forwarders.Done()
		for s := range ch { // ends when Follow closes ch after ctx is cancelled
			select {
			case a.sigs <- s:
			case <-ctx.Done():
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
	a.alerter.Observe(a.sessions)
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
	_, idx := RenderLines(a.sessions, a.offline, a.width, a.cursor)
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

func (a *App) View() string {
	head := []string{Header(a.sessions, a.width), Rule(a.width)}
	if !a.loaded {
		return strings.Join(append(head, dim.Render(runewidthTruncate("  Loading…", a.width))), "\n")
	}
	lines, _ := RenderLines(a.sessions, a.offline, a.width, a.cursor)
	if a.status != "" {
		lines = append(lines, "", dim.Render(runewidthTruncate("  "+a.status, a.width)))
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
