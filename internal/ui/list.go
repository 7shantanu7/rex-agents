package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/model"
)

var (
	stateStyle = map[model.State]lipgloss.Style{
		model.Blocked: lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true),
		model.Done:    lipgloss.NewStyle().Foreground(lipgloss.Color("42")),
		model.Working: lipgloss.NewStyle().Foreground(lipgloss.Color("39")),
		model.Idle:    lipgloss.NewStyle().Foreground(lipgloss.Color("245")),
		model.Error:   lipgloss.NewStyle().Foreground(lipgloss.Color("196")),
	}
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	selected = lipgloss.NewStyle().Reverse(true)
)

// Key identifies a session across hosts.
func Key(s model.Session) string {
	if s.Host == "" {
		return s.BlockID
	}
	return s.Host + "/" + s.BlockID
}

// RenderLines draws the list: one line per session in state order, then one
// dim line per offline host. idx[i] is the Key of line i's session, or "".
// Every line fits in width cells.
func RenderLines(ss []model.Session, offline map[string]error, width, cursor int) (lines []string, idx []string) {
	if width < 10 {
		width = 10
	}
	ss = append([]model.Session(nil), ss...)
	collect.SortSessions(ss)
	for i, s := range ss {
		text := s.State.Mark() + " "
		if s.Project != "" {
			text += s.Project + "  "
		}
		text += s.Topic
		if s.Host != "" {
			text += "  @" + s.Host
		}
		if i < 9 {
			text = fmt.Sprintf("%d %s", i+1, text)
		} else {
			text = "  " + text
		}
		text = runewidth.Truncate(text, width, "…")
		style := stateStyle[s.State]
		if i == cursor {
			style = selected
		}
		lines = append(lines, style.Render(text))
		idx = append(idx, Key(s))
	}
	hosts := make([]string, 0, len(offline))
	for h := range offline {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	for _, h := range hosts {
		lines = append(lines, dim.Render(runewidth.Truncate(fmt.Sprintf("  %s offline: %v", h, offline[h]), width, "…")))
		idx = append(idx, "")
	}
	if len(lines) == 0 {
		lines = append(lines, dim.Render(runewidth.Truncate("  No Claude Code sessions right now.", width, "…")))
		idx = append(idx, "")
	}
	return lines, idx
}

// Header is the one-line summary above the list. It fits in width cells.
func Header(ss []model.Session, width int) string {
	var counts [5]int
	for _, s := range ss {
		counts[s.State]++
	}
	plain, styled := "mission", "mission"
	for st := model.Blocked; st <= model.Error; st++ {
		if counts[st] > 0 {
			part := fmt.Sprintf("%s %d %s", st.Mark(), counts[st], st.Label())
			plain += "  " + part
			styled += "  " + stateStyle[st].Render(part)
		}
	}
	if runewidth.StringWidth(plain) <= width {
		return styled
	}
	return runewidthTruncate(plain, width)
}

func runewidthTruncate(s string, width int) string {
	return runewidth.Truncate(strings.ReplaceAll(s, "\n", " "), max(width, 1), "…")
}
