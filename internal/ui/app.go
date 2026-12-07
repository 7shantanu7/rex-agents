package ui

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/config"
	"rex-mission-control/internal/jump"
	"rex-mission-control/internal/live"
	"rex-mission-control/internal/match"
	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

// AppConfig is what `mission watch` needs.
type AppConfig struct {
	// Source sends every host result until ctx ends, then closes: the hub,
	// which runs the feeds or follows the list that does.
	Source       func(ctx context.Context) <-chan collect.HostResult
	Runner       rexcli.Runner // for jumps and manual refresh
	Timeout      time.Duration // per-host limit on manual refresh; default 5s
	Client       string        // --client override for jumps
	Pick         bool          // exit after one jump
	OwnPane      string        // this list's Rex pane (REX_BLOCK); the list exits once it's gone
	AlertPath    string        // optional; leave empty when the hub leader handles alerts
	OnRefresh    func()        // optional; called on r to poke the hub leader to recheck hosts
	Settings     config.Config // zero value means the defaults
	SettingsPath string        // where r re-reads the settings from; "" never re-reads
}

type (
	resultMsg  collect.HostResult
	refreshMsg []collect.HostResult
	sourceEnd  struct{}
	clockMsg   struct{}
	blinkMsg   struct{}
	jumpMsg    struct{ err error }
	peekMsg    struct {
		key   string
		lines []string
		err   error
	}
)

// App is the Bubble Tea model behind `mission watch`.
type App struct {
	cfg      AppConfig
	ctx      context.Context
	cancel   context.CancelFunc
	results  <-chan collect.HostResult
	ended    chan struct{} // closed when the source has stopped (its rex processes are gone)
	endOnce  sync.Once
	hosts    map[string]collect.HostResult
	alerter  *live.Alerter
	sessions []model.Session
	offline  map[string]error
	cursor   int
	selKey   string // the selected session; the cursor follows it when rows reorder
	top      int    // the first list line shown, so the selected card stays in view
	loaded   bool   // the first result has arrived
	paneSeen bool   // a local snapshot has listed this list's own pane
	width    int
	height   int
	status   string

	blinking bool // the blink timer is running: some session needs you
	blinkOff bool // the ▲ marks are hidden this phase

	filtering     bool
	filter        string
	attentionOnly bool
	peeking       bool
	peekKey       string
	peekLines     []string
	peekErr       string
}

func NewApp(ctx context.Context, cfg AppConfig) *App {
	if cfg.Settings.List.RefreshSeconds == 0 { // not loaded: use the defaults
		cfg.Settings = config.Default()
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	var alerter *live.Alerter
	if cfg.AlertPath != "" {
		alerter = live.NewAlerter(cfg.AlertPath)
	}
	ctx, cancel := context.WithCancel(ctx)
	return &App{
		cfg: cfg, ctx: ctx, cancel: cancel, ended: make(chan struct{}),
		hosts: map[string]collect.HostResult{}, offline: map[string]error{},
		alerter: alerter, width: 80,
	}
}

func (a *App) Init() tea.Cmd {
	a.results = a.cfg.Source(a.ctx)
	return tea.Batch(a.next(), a.clock())
}

// next waits for the source's next result.
func (a *App) next() tea.Cmd {
	return func() tea.Msg {
		r, ok := <-a.results
		if !ok {
			a.endOnce.Do(func() { close(a.ended) })
			return sourceEnd{}
		}
		return resultMsg(r)
	}
}

// clock redraws now and then so ages stay current (they change by the minute).
func (a *App) clock() tea.Cmd {
	return tea.Tick(30*time.Second, func(time.Time) tea.Msg { return clockMsg{} })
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

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		// Draw one column short of the pane: after a line that fills the last
		// column, the renderer's clear-to-end-of-line erases its final cell.
		a.width, a.height = max(m.Width-1, 1), m.Height
	case resultMsg:
		if r := collect.HostResult(m); a.cfg.OwnPane != "" && r.Host == "" && r.Err == nil {
			// Closing a pane in the Rex app leaves its program running, so exit
			// once our pane is gone. A joining list first gets a snapshot older
			// than its pane: only act after having seen the pane once.
			if r.HasPane(a.cfg.OwnPane) {
				a.paneSeen = true
			} else if a.paneSeen {
				return a, tea.Quit
			}
		}
		a.loaded = true
		a.store(collect.HostResult(m))
		a.rebuild()
		return a, tea.Batch(a.next(), a.startBlink(), a.syncPeek())
	case refreshMsg:
		a.loaded = true
		for _, r := range m {
			a.store(r)
		}
		a.rebuild()
		return a, tea.Batch(a.startBlink(), a.syncPeek())
	case sourceEnd:
		return a, nil
	case clockMsg:
		return a, a.clock()
	case blinkMsg:
		if !a.cfg.Settings.List.Blink || !a.needsYou() {
			a.blinking, a.blinkOff = false, false
			return a, nil
		}
		a.blinkOff = !a.blinkOff
		return a, a.blinkTick()
	case jumpMsg:
		if m.err != nil {
			a.status = firstLine(m.err.Error())
		} else if a.cfg.Pick {
			return a, tea.Quit
		}
	case peekMsg:
		if m.key != a.peekKey {
			return a, nil
		}
		if m.err != nil {
			a.peekErr = firstLine(m.err.Error())
			a.peekLines = nil
		} else {
			a.peekErr = ""
			a.peekLines = m.lines
		}
	case tea.KeyMsg:
		if a.filtering && m.Type == tea.KeyRunes && !m.Alt {
			a.filter += string(m.Runes)
			a.rebuild()
			return a, a.syncPeek()
		}
		return a, a.key(m.String())
	case tea.MouseMsg:
		switch {
		case m.Button == tea.MouseButtonWheelUp:
			a.moveTo(a.cursor - 1)
			return a, a.syncPeek()
		case m.Button == tea.MouseButtonWheelDown:
			a.moveTo(a.cursor + 1)
			return a, a.syncPeek()
		case m.Action == tea.MouseActionPress && m.Button == tea.MouseButtonLeft:
			if i := a.sessionAt(m.Y); i >= 0 {
				a.moveTo(i)
				return a, a.jumpTo(i)
			}
		}
	}
	return a, nil
}

func (a *App) key(k string) tea.Cmd {
	if a.filtering {
		return a.filterKey(k)
	}
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "esc": // clear active filter/peek first; then close picker or docked list if configured
		if a.filter != "" {
			a.filter = ""
			a.rebuild()
			return a.syncPeek()
		}
		if a.peeking {
			a.peeking = false
			return nil
		}
		if a.cfg.Pick || a.cfg.Settings.List.EscQuits {
			return tea.Quit
		}
	case "/":
		a.filtering = true
	case "up", "k":
		a.moveTo(a.cursor - 1)
		return a.syncPeek()
	case "down", "j":
		a.moveTo(a.cursor + 1)
		return a.syncPeek()
	case "enter":
		return a.jumpTo(a.cursor)
	case "n":
		return a.jumpNextWaiting()
	case "i":
		a.cfg.Settings.List.ShowIdle = !a.cfg.Settings.List.ShowIdle
		a.attentionOnly = false
		a.rebuild()
		return a.syncPeek()
	case "c":
		a.cfg.Settings.List.Compact = !a.cfg.Settings.List.Compact
	case "a":
		a.attentionOnly = !a.attentionOnly
		a.rebuild()
		return a.syncPeek()
	case "p", " ":
		a.peeking = !a.peeking
		if !a.peeking {
			return nil
		}
		a.peekKey = ""
		return a.syncPeek()
	case "r":
		a.reloadSettings()
		a.rebuild()
		if a.cfg.OnRefresh != nil {
			a.cfg.OnRefresh()
		}
		var peekCmd tea.Cmd
		if a.peeking && len(a.sessions) > 0 {
			a.peekKey = ""
			peekCmd = a.syncPeek()
		}
		return tea.Batch(a.startBlink(), a.refreshCmd(), peekCmd)
	default:
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			return a.jumpTo(int(k[0] - '1'))
		}
	}
	return nil
}

func (a *App) filterKey(k string) tea.Cmd {
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "esc":
		a.filtering = false
		a.filter = ""
		a.rebuild()
		return a.syncPeek()
	case "enter":
		a.filtering = false
		if len(a.sessions) > 0 {
			return a.jumpTo(a.cursor)
		}
		return nil
	case "up", "ctrl+p":
		a.moveTo(a.cursor - 1)
		return a.syncPeek()
	case "down", "ctrl+n":
		a.moveTo(a.cursor + 1)
		return a.syncPeek()
	case "backspace", "ctrl+h":
		if rs := []rune(a.filter); len(rs) > 0 {
			a.filter = string(rs[:len(rs)-1])
			a.rebuild()
			return a.syncPeek()
		}
	case "ctrl+u":
		a.filter = ""
		a.rebuild()
		return a.syncPeek()
	case " ":
		a.filter += " "
		a.rebuild()
		return a.syncPeek()
	default:
		if rs := []rune(k); len(rs) == 1 && unicode.IsPrint(rs[0]) {
			a.filter += k
			a.rebuild()
			return a.syncPeek()
		}
	}
	return nil
}

func (a *App) jumpNextWaiting() tea.Cmd {
	s, err := match.Next(a.sessions)
	if err != nil {
		a.status = err.Error()
		return nil
	}
	target := -1
	for i, cand := range a.sessions {
		if Key(cand) == Key(s) {
			target = i
			break
		}
	}
	// If already on that session, cycle to another waiting session if one exists.
	if target == a.cursor && len(a.sessions) > 1 {
		for off := 1; off < len(a.sessions); off++ {
			idx := (a.cursor + off) % len(a.sessions)
			if isWaiting(a.sessions[idx].State) {
				target = idx
				break
			}
		}
	}
	if target < 0 {
		return nil
	}
	a.moveTo(target)
	return tea.Batch(a.jumpTo(target), a.syncPeek())
}

func isWaiting(st model.State) bool {
	return st == model.Blocked || st == model.Done || st == model.Error
}

func (a *App) syncPeek() tea.Cmd {
	if !a.peeking {
		return nil
	}
	if len(a.sessions) == 0 {
		a.peekKey, a.peekLines, a.peekErr = "", nil, ""
		return nil
	}
	s := a.sessions[a.cursor]
	k := Key(s)
	if k == a.peekKey {
		return nil
	}
	a.peekKey, a.peekLines, a.peekErr = k, nil, ""
	if a.cfg.Runner == nil {
		return nil
	}
	timeout := a.cfg.Timeout
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(a.ctx, timeout)
		defer cancel()
		out, err := rexcli.Client{R: a.cfg.Runner, Host: s.Host}.Capture(cctx, s.BlockID)
		if err != nil {
			return peekMsg{key: k, err: err}
		}
		return peekMsg{key: k, lines: tailLines(out, 8)}
	}
}

func (a *App) refreshCmd() tea.Cmd {
	if a.cfg.Runner == nil {
		return nil
	}
	keep := a.cfg.Settings.KeepHost
	timeout := a.cfg.Timeout
	return func() tea.Msg {
		return refreshMsg(collect.CollectAll(a.ctx, a.cfg.Runner, timeout, keep))
	}
}

func (a *App) jumpTo(i int) tea.Cmd {
	if i < 0 || i >= len(a.sessions) {
		return nil
	}
	s := a.sessions[i]
	a.status = ""
	return func() tea.Msg { return jumpMsg{jump.Go(a.ctx, a.cfg.Runner, s, a.cfg.Client)} }
}

// store keeps a host's latest result. A result with an error marks the host
// offline and clears its sessions, which can't be trusted any more.
func (a *App) store(r collect.HostResult) { a.hosts[r.Host] = r }

// Shutdown stops the source and waits (up to 3s) for its rex processes to
// exit, so quitting leaves nothing running.
func (a *App) Shutdown() {
	a.cancel()
	if a.results == nil {
		return
	}
	go func() { // drain, so the source can finish and close
		for range a.results {
		}
		a.endOnce.Do(func() { close(a.ended) })
	}()
	select {
	case <-a.ended:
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
	a.offline = map[string]error{}
	for h, r := range a.hosts {
		if !a.cfg.Settings.KeepHost(h) {
			continue
		}
		all = append(all, r)
		if r.Err != nil {
			a.offline[hostLabel(h)] = r.Err
		}
	}
	a.sessions = collect.Flatten(all)
	if a.alerter != nil {
		a.alerter.Observe(a.sessions) // alerts still fire for sessions the list hides
	}
	if a.attentionOnly {
		shown := a.sessions[:0]
		for _, s := range a.sessions {
			if isWaiting(s.State) {
				shown = append(shown, s)
			}
		}
		a.sessions = shown
	} else if !a.cfg.Settings.List.ShowIdle {
		shown := a.sessions[:0]
		for _, s := range a.sessions {
			if s.State != model.Idle {
				shown = append(shown, s)
			}
		}
		a.sessions = shown
	}
	if q := strings.TrimSpace(a.filter); q != "" {
		shown := a.sessions[:0]
		for _, s := range a.sessions {
			if matchesFilter(s, q) {
				shown = append(shown, s)
			}
		}
		a.sessions = shown
	}
	if len(a.sessions) == 0 {
		a.cursor, a.selKey = 0, ""
		return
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

func (a *App) topBar() (string, bool) {
	if !a.filtering && a.filter == "" && !a.attentionOnly {
		return "", false
	}
	var parts []string
	if a.attentionOnly {
		parts = append(parts, "attention")
	}
	if a.filtering {
		parts = append(parts, "/"+a.filter+"▏")
	} else if a.filter != "" {
		parts = append(parts, "/"+a.filter)
	}
	return " " + strings.Join(parts, " · "), true
}

func (a *App) headRows() int {
	if _, ok := a.topBar(); ok {
		return headerRows + 1
	}
	return headerRows
}

// sessionAt maps a screen row to the index of the session drawn there, or -1.
func (a *App) sessionAt(y int) int {
	head := a.headRows()
	if y < head {
		return -1
	}
	peekRows := len(a.peekPanel())
	if a.height > 0 && peekRows > 0 && y >= a.height-peekRows {
		return -1
	}
	_, idx := RenderLinesOpts(a.sessions, a.offline, a.width, a.cursor, a.listOpts())
	row := y - head + a.top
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
	if barText, ok := a.topBar(); ok {
		style := dim
		if a.filtering {
			style = bar
		}
		head = append(head, style.Render(runewidthTruncate(barText, a.width)))
	}
	opts := a.listOpts()
	if !a.loaded {
		return strings.Join(append(head, dim.Render(runewidthTruncate("  Loading…", a.width))), "\n")
	}
	lines, idx := RenderLinesOpts(a.sessions, a.offline, a.width, a.cursor, opts)
	if a.status != "" {
		lines = append(lines, "")
		for _, l := range wrap(a.status, a.width-2) {
			lines = append(lines, dim.Render("  "+l))
		}
	}
	peek := a.peekPanel()
	// Show the rows that fit, scrolled so the selected card stays in view.
	if room := a.height - len(head) - len(peek); a.height > 0 && len(lines) > room {
		room = max(room, 0)
		a.scrollTo(idx, room)
		lines = lines[a.top:min(a.top+room, len(lines))]
	} else {
		a.top = 0
	}
	out := append(head, lines...)
	out = append(out, peek...)
	return strings.Join(out, "\n")
}

func (a *App) peekPanel() []string {
	if !a.peeking || len(a.sessions) == 0 {
		return nil
	}
	maxBody := 8
	if a.height > 0 {
		avail := a.height - a.headRows() - 3 // leave at least 2 list lines + rule
		if avail < 2 {
			return nil
		}
		maxBody = min(maxBody, max(avail/2, 2))
	}
	panel := []string{Rule(a.width)}
	switch {
	case a.peekErr != "":
		panel = append(panel, dim.Render(runewidthTruncate("  "+a.peekErr, a.width)))
	case a.peekLines == nil:
		panel = append(panel, dim.Render(runewidthTruncate("  Loading screen…", a.width)))
	case len(a.peekLines) == 0:
		panel = append(panel, dim.Render(runewidthTruncate("  (empty screen)", a.width)))
	default:
		body := a.peekLines
		if len(body) > maxBody {
			body = body[len(body)-maxBody:]
		}
		for _, l := range body {
			panel = append(panel, dim.Render(runewidthTruncate("  "+l, a.width)))
		}
	}
	return panel
}

func matchesFilter(s model.Session, q string) bool {
	low := strings.ToLower(q)
	for _, field := range []string{s.Topic, s.Project, s.HostName(), s.Kind, s.Msg, s.BlockID} {
		if strings.Contains(strings.ToLower(field), low) {
			return true
		}
	}
	return false
}

// tailLines strips ANSI/control characters and returns up to n non-empty lines
// from the end of a captured terminal screen.
func tailLines(screen string, n int) []string {
	raw := strings.Split(strings.ReplaceAll(screen, "\r\n", "\n"), "\n")
	var clean []string
	for _, l := range raw {
		l = ansi.Strip(l)
		l = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, l)
		l = strings.TrimRight(l, " ")
		if strings.TrimSpace(l) != "" {
			clean = append(clean, l)
		}
	}
	if len(clean) > n {
		clean = clean[len(clean)-n:]
	}
	return clean
}

// scrollTo moves the view (a.top) the least needed for every line of the
// selected card to be among the room lines shown.
func (a *App) scrollTo(idx []string, room int) {
	first, last := -1, -1
	for i, k := range idx {
		if k == a.selKey && k != "" {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first >= 0 {
		if first < a.top {
			a.top = first
		}
		if last >= a.top+room {
			a.top = last - room + 1
		}
	}
	a.top = min(max(a.top, 0), max(len(idx)-room, 0))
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
