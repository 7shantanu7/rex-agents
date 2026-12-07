package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/config"
	"rex-mission-control/internal/model"
)

var (
	stateColor                      map[model.State]lipgloss.Color
	title, dim, topic, topicHi, bar lipgloss.Style

	now = time.Now
)

func init() { ApplyColors(config.Default().Colors) }

// ApplyColors sets the list's colors from the settings.
func ApplyColors(c config.Colors) {
	stateColor = map[model.State]lipgloss.Color{
		model.Blocked: lipgloss.Color(c.NeedsYou),
		model.Done:    lipgloss.Color(c.Done),
		model.Working: lipgloss.Color(c.Working),
		model.Idle:    lipgloss.Color(c.Idle),
		model.Error:   lipgloss.Color(c.Error),
	}
	accent := lipgloss.Color(c.Accent)
	title = lipgloss.NewStyle().Foreground(accent).Bold(true)
	bar = lipgloss.NewStyle().Foreground(accent)
	dim = lipgloss.NewStyle().Foreground(lipgloss.Color(c.Dim))
	topic = lipgloss.NewStyle().Foreground(lipgloss.Color(c.Text))
	if c.Text == config.Default().Colors.Text {
		topicHi = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "235", Dark: "252"}).Bold(false)
	} else {
		topicHi = lipgloss.NewStyle().Foreground(lipgloss.Color(c.Text)).Bold(true)
	}
}

// ListOpts are the display settings and the blink phase.
type ListOpts struct {
	BlinkOff    bool // hide the ▲ of sessions that need you this phase
	HideAge     bool
	HideProject bool
	Compact     bool // one line per session, no gaps
}

func stateStyle(st model.State) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(stateColor[st])
}

// Key identifies a session across hosts.
func Key(s model.Session) string {
	if s.Host == "" {
		return s.BlockID
	}
	return s.Host + "/" + s.BlockID
}

// RenderLines draws the list: a two-line card per session in state order
// (mark, topic and age; then the project, dim), a blank line between cards, then
// a short footer line per offline host. idx[i] is the Key of the session that
// line i belongs to, or "". Every line fits in width cells.
func RenderLines(ss []model.Session, offline map[string]error, width, cursor int) (lines []string, idx []string) {
	return RenderLinesOpts(ss, offline, width, cursor, ListOpts{})
}

// RenderLinesOpts is RenderLines with display settings.
func RenderLinesOpts(ss []model.Session, offline map[string]error, width, cursor int, o ListOpts) (lines []string, idx []string) {
	width = max(width, 8)
	ss = append([]model.Session(nil), ss...)
	collect.SortSessions(ss)
	add := func(line, key string) { lines, idx = append(lines, line), append(idx, key) }
	for i, s := range ss {
		if i > 0 && !o.Compact {
			add("", "")
		}
		gutter, ts := "  ", topic
		if i == cursor {
			gutter, ts = bar.Render("▌")+" ", topicHi
		}
		age := ""
		if !s.Since.IsZero() && !o.HideAge {
			if now().Sub(s.Since) < time.Minute {
				age = "now" // seconds would need a redraw every second
			} else {
				age = Age(s.Since, now())
			}
		}
		t := s.Topic
		if t == "" {
			t = "untitled"
		}
		if s.Subagents > 0 && (o.Compact || o.HideProject) {
			t += fmt.Sprintf(" +%d", s.Subagents)
		}
		// Line 1: gutter(2) mark(1) space(1) topic … age
		room := width - 4 - runewidth.StringWidth(age) - 1
		if room < 6 {
			age, room = "", width-4 // too narrow for the age
		}
		t = runewidthTruncate(t, max(room, 1))
		pad := max(width-4-runewidth.StringWidth(t)-runewidth.StringWidth(age), 0)
		mark := stateStyle(s.State).Render(s.State.Mark())
		if o.BlinkOff && s.State == model.Blocked {
			mark = " "
		}
		add(gutter+mark+" "+ts.Render(t)+strings.Repeat(" ", pad)+dim.Render(age), Key(s))
		if o.Compact {
			continue
		}
		if !o.HideProject {
			// Line 2: the project, remote host, and active subagent count, all dim.
			where := s.Project
			if where == "" {
				where = "claude"
			}
			if s.Host != "" {
				where += " @" + s.Host
			}
			if s.Subagents > 0 {
				where += fmt.Sprintf(" +%d", s.Subagents)
			}
			add(gutter+"  "+dim.Render(runewidthTruncate(where, width-4)), Key(s))
		}
		if detail := sessionDetail(s); detail != "" {
			add(gutter+"  "+dim.Render(runewidthTruncate(detail, width-4)), Key(s))
		}
	}
	hosts := make([]string, 0, len(offline))
	for h := range offline {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	if len(hosts) > 0 && len(ss) > 0 {
		add("", "")
	}
	for _, h := range hosts {
		add(dim.Render(runewidthTruncate("  ⚠ "+h+" offline", width)), "")
	}
	if len(lines) == 0 {
		add(dim.Render(runewidthTruncate("  No Claude sessions", width)), "")
	}
	return lines, idx
}

// Header is the title line: the title (list.title, "agents" by default) on
// the left, a count per state on the right (▲1 ✔2 ●1). The counts go when
// they don't fit. It fits in width cells.
func Header(ss []model.Session, width int) string {
	return HeaderOpts(ss, width, config.Default().List.Title, false)
}

// HeaderOpts is Header with a title of its own ("" for none) and the blink
// phase: when blinkOff is true, the ▲ of the "needs you" count is a space.
func HeaderOpts(ss []model.Session, width int, titleText string, blinkOff bool) string {
	var counts [5]int
	for _, s := range ss {
		counts[s.State]++
	}
	var plainParts, styled []string
	for st := model.Blocked; st <= model.Error; st++ {
		if counts[st] > 0 {
			mark := st.Mark()
			if blinkOff && st == model.Blocked {
				mark = " "
			}
			p := fmt.Sprintf("%s%d", mark, counts[st])
			plainParts = append(plainParts, p)
			styled = append(styled, stateStyle(st).Render(p))
		}
	}
	name := ""
	if titleText != "" {
		name = " " + titleText
	}
	right := strings.Join(plainParts, " ") + " "
	gap := width - runewidth.StringWidth(name) - runewidth.StringWidth(right)
	if len(plainParts) == 0 || gap < 1 {
		return title.Render(runewidthTruncate(name, width))
	}
	return title.Render(name) + strings.Repeat(" ", gap) + strings.Join(styled, " ") + " "
}

// Rule is the thin line under the header.
func Rule(width int) string {
	return dim.Render(strings.Repeat("─", max(width, 1)))
}

func runewidthTruncate(s string, width int) string {
	return runewidth.Truncate(strings.ReplaceAll(s, "\n", " "), max(width, 1), "…")
}

// sessionDetail returns a one-line reason why a session needs attention
// (blocked or errored), or "" when none applies.
func sessionDetail(s model.Session) string {
	if s.State != model.Blocked && s.State != model.Error {
		return ""
	}
	if s.Kind != "" && s.Msg != "" {
		if strings.HasPrefix(strings.ToLower(s.Msg), strings.ToLower(s.Kind)) {
			return s.Msg
		}
		return s.Kind + ": " + s.Msg
	}
	if s.Kind != "" {
		return s.Kind
	}
	return s.Msg
}
