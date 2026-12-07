package ui

import (
	"context"
	"sort"
	"strings"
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
	width    int
	height   int
	status   string
}

func NewApp(ctx context.Context, cfg AppConfig) *App {
	if cfg.Refresh == 0 {
		cfg.Refresh = 30 * time.Second
	}
	return &App{
		cfg: cfg, ctx: ctx,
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
		for _, r := range m {
			a.store(r)
		}
		a.rebuild()
	case hostMsg:
		a.store(collect.HostResult(m))
		a.rebuild()
	case sigMsg:
		cmds := []tea.Cmd{a.listen()}
		if m.Down {
			a.offline[hostLabel(m.Host)] = m.Err
		}
		if m.Changed {
			cmds = append(cmds, a.collectHost(m.Host))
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
			if row := m.Y - 1; row >= 0 && row < len(a.sessions) {
				a.cursor = row
				return a, a.jumpTo(row)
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
		if a.cursor > 0 {
			a.cursor--
		}
	case "down", "j":
		if a.cursor < len(a.sessions)-1 {
			a.cursor++
		}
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
// set of Rex sessions on that host changed.
func (a *App) store(r collect.HostResult) {
	a.results[r.Host] = r
	if r.Err != nil {
		a.offline[hostLabel(r.Host)] = r.Err
		return
	}
	delete(a.offline, hostLabel(r.Host))
	ids := a.sessionIDs(r.Host)
	key := strings.Join(ids, ",")
	if f, ok := a.follows[r.Host]; ok && f.sessions == key {
		return
	}
	if f, ok := a.follows[r.Host]; ok {
		f.cancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.follows[r.Host] = followed{cancel, key}
	ch := live.Follow(ctx, a.cfg.Streamer, r.Host, ids, live.Options{})
	go func() {
		for s := range ch {
			select {
			case a.sigs <- s:
			case <-ctx.Done():
				return
			}
		}
	}()
}

// sessionIDs lists every Rex session on a host, Claude or not, so a session
// where Claude starts later is already followed.
func (a *App) sessionIDs(host string) []string {
	ctx, cancel := context.WithTimeout(a.ctx, a.cfg.Timeout)
	defer cancel()
	ss, err := rexcli.Client{R: a.cfg.Runner, Host: host}.Sessions(ctx)
	if err != nil {
		return nil
	}
	ids := make([]string, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	sort.Strings(ids)
	return ids
}

func (a *App) rebuild() {
	var all []collect.HostResult
	for _, r := range a.results {
		all = append(all, r)
	}
	a.sessions = collect.Flatten(all)
	a.alerter.Observe(a.sessions)
	if a.cursor >= len(a.sessions) {
		a.cursor = max(0, len(a.sessions)-1)
	}
}

func (a *App) View() string {
	lines, _ := RenderLines(a.sessions, a.offline, a.width, a.cursor)
	out := Header(a.sessions, a.width) + "\n" + strings.Join(lines, "\n")
	if a.status != "" {
		out += "\n" + dim.Render(a.status)
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
