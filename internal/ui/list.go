package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/model"
)

var (
	stateColor = map[model.State]lipgloss.Color{
		model.Blocked: "214", // amber: needs you
		model.Done:    "114", // green
		model.Working: "75",  // blue
		model.Idle:    "244", // grey
		model.Error:   "203", // red
	}
	accent  = lipgloss.Color("141")
	title   = lipgloss.NewStyle().Foreground(accent).Bold(true)
	dim     = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	topic   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	topicHi = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	bar     = lipgloss.NewStyle().Foreground(accent)

	now = time.Now
)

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
	return RenderLinesBlink(ss, offline, width, cursor, false)
}

// RenderLinesBlink is RenderLines with the blink phase: when blinkOff is
// true, the ▲ of each session that needs you is drawn as a space.
func RenderLinesBlink(ss []model.Session, offline map[string]error, width, cursor int, blinkOff bool) (lines []string, idx []string) {
	width = max(width, 8)
	ss = append([]model.Session(nil), ss...)
	collect.SortSessions(ss)
	add := func(line, key string) { lines, idx = append(lines, line), append(idx, key) }
	for i, s := range ss {
		if i > 0 {
			add("", "")
		}
		gutter, ts := "  ", topic
		if i == cursor {
			gutter, ts = bar.Render("▌")+" ", topicHi
		}
		age := ""
		if !s.Since.IsZero() {
			age = Age(s.Since, now())
		}
		t := s.Topic
		if t == "" {
			t = "untitled"
		}
		// Line 1: gutter(2) mark(1) space(1) topic … age
		room := width - 4 - runewidth.StringWidth(age) - 1
		if room < 6 {
			age, room = "", width-4 // too narrow for the age
		}
		t = runewidthTruncate(t, max(room, 1))
		pad := max(width-4-runewidth.StringWidth(t)-runewidth.StringWidth(age), 0)
		mark := stateStyle(s.State).Render(s.State.Mark())
		if blinkOff && s.State == model.Blocked {
			mark = " "
		}
		add(gutter+mark+" "+ts.Render(t)+strings.Repeat(" ", pad)+dim.Render(age), Key(s))
		// Line 2: the project and, for remote sessions, the host, both dim.
		where := s.Project
		if where == "" {
			where = "claude"
		}
		if s.Host != "" {
			where += " @" + s.Host
		}
		add(gutter+"  "+dim.Render(runewidthTruncate(where, width-4)), Key(s))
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

// Header is the title line: "mission" on the left, a count per state on the
// right (▲1 ✔2 ●1). The counts go when they don't fit. It fits in width cells.
func Header(ss []model.Session, width int) string { return HeaderBlink(ss, width, false) }

// HeaderBlink is Header with the blink phase: when blinkOff is true, the ▲
// of the "needs you" count is drawn as a space.
func HeaderBlink(ss []model.Session, width int, blinkOff bool) string {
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
	name := " mission"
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
