package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"rex-mission-control/internal/config"
	"rex-mission-control/internal/model"
)

func plain(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}

func fixedNow(t *testing.T) time.Time {
	t.Helper()
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	old := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = old })
	return at
}

// Each session is a two-line card: mark, topic and age, then the project, dim.
func TestCardShowsProjectAgeAndTopic(t *testing.T) {
	at := fixedNow(t)
	ss := []model.Session{{BlockID: "b1", State: model.Working, Project: "api", Topic: "Fix login", Since: at.Add(-5 * time.Minute)}}
	lines, idx := RenderLines(ss, nil, 30, -1)
	p := plain(lines)
	if len(p) != 2 {
		t.Fatalf("lines %q", p)
	}
	if !strings.Contains(p[0], "●") || !strings.Contains(p[0], "Fix login") || !strings.HasSuffix(strings.TrimRight(p[0], " "), "5m") {
		t.Fatalf("first line %q", p[0])
	}
	if !strings.Contains(p[1], "api") || strings.Contains(p[1], "Fix login") {
		t.Fatalf("second line %q", p[1])
	}
	if !strings.Contains(lines[1], dim.Render("api")) {
		t.Fatalf("project line is not dim: %q", lines[1])
	}
	if idx[0] != "b1" || idx[1] != "b1" {
		t.Fatalf("idx %v", idx)
	}
}

func TestCardsSeparatedByBlankLine(t *testing.T) {
	ss := []model.Session{
		{BlockID: "a", State: model.Done, Project: "web", Topic: "one"},
		{BlockID: "b", State: model.Done, Project: "web", Topic: "two"},
	}
	lines, idx := RenderLines(ss, nil, 30, -1)
	if len(lines) != 5 || strings.TrimSpace(ansi.Strip(lines[2])) != "" || idx[2] != "" || idx[3] != "b" {
		t.Fatalf("lines %q idx %v", plain(lines), idx)
	}
}

func TestEveryLineFitsWidth(t *testing.T) {
	ss := []model.Session{{State: model.Working, Project: strings.Repeat("p", 50), Topic: strings.Repeat("修", 40), Host: "Oracle_Server"}}
	for _, w := range []int{12, 20, 30} {
		lines, _ := RenderLines(ss, map[string]error{"Oracle_Server": errors.New("x")}, w, 0)
		for _, l := range lines {
			if lipgloss.Width(l) > w {
				t.Fatalf("width %d > %d: %q", lipgloss.Width(l), w, ansi.Strip(l))
			}
		}
	}
}

func TestSelectedCardHasBar(t *testing.T) {
	ss := []model.Session{
		{BlockID: "a", State: model.Done, Project: "web", Topic: "one"},
		{BlockID: "b", State: model.Done, Project: "web", Topic: "two"},
	}
	p := plain(must(RenderLines(ss, nil, 30, 1)))
	if strings.HasPrefix(p[0], "▌") || !strings.HasPrefix(p[3], "▌") || !strings.HasPrefix(p[4], "▌") {
		t.Fatalf("lines %q", p)
	}
}

func must(lines, _ []string) []string { return lines }

func TestListGroupsInStateOrder(t *testing.T) {
	ss := []model.Session{
		{BlockID: "i", State: model.Idle, Topic: "resting"},
		{BlockID: "w", State: model.Working, Project: "api", Topic: "building"},
		{BlockID: "b", State: model.Blocked, Project: "web", Topic: "asks"},
	}
	lines, idx := RenderLines(ss, nil, 80, -1)
	all := strings.Join(plain(lines), "\n")
	bi, wi, ii := strings.Index(all, "asks"), strings.Index(all, "building"), strings.Index(all, "resting")
	if !(bi < wi && wi < ii) {
		t.Fatalf("order wrong:\n%s", all)
	}
	if idx[0] != "b" || idx[6] != "i" {
		t.Fatalf("row index %v", idx)
	}
}

func TestListShowsHostForRemoteOnly(t *testing.T) {
	ss := []model.Session{
		{State: model.Done, Project: "infra", Topic: "deploy", Host: "Oracle_Server"},
		{State: model.Done, Project: "web", Topic: "login"},
	}
	all := strings.Join(plain(must(RenderLines(ss, nil, 80, -1))), "\n")
	if !strings.Contains(all, "@Oracle_Server") || strings.Contains(all, "@local") {
		t.Fatalf("lines %q", all)
	}
}

func TestListOfflineHostIsShortFooter(t *testing.T) {
	lines, idx := RenderLines(nil, map[string]error{"Oracle_Server": errors.New("rex -S Oracle_Server: timeout")}, 80, -1)
	all := strings.Join(plain(lines), "\n")
	if !strings.Contains(all, "Oracle_Server offline") || strings.Contains(all, "timeout") {
		t.Fatalf("lines %q", all)
	}
	for _, k := range idx {
		if k != "" {
			t.Fatalf("idx %v", idx)
		}
	}
}

func TestListEmpty(t *testing.T) {
	all := strings.Join(plain(must(RenderLines(nil, nil, 80, -1))), "\n")
	if !strings.Contains(all, "No Claude sessions") {
		t.Fatalf("lines %q", all)
	}
}

// While blinking is in its off phase, the ▲ of a session that needs you (and
// of the header count) is hidden; other marks and the layout stay put.
func TestBlinkHidesNeedsYouMark(t *testing.T) {
	ss := []model.Session{
		{BlockID: "b", State: model.Blocked, Project: "web", Topic: "asks"},
		{BlockID: "d", State: model.Done, Project: "api", Topic: "fine"},
	}
	on := plain(must(RenderLinesOpts(ss, nil, 30, -1, ListOpts{})))
	off := plain(must(RenderLinesOpts(ss, nil, 30, -1, ListOpts{BlinkOff: true})))
	if !strings.Contains(on[0], "▲") || strings.Contains(off[0], "▲") || !strings.Contains(off[3], "✔") {
		t.Fatalf("on %q off %q", on, off)
	}
	if len([]rune(on[0])) != len([]rune(off[0])) {
		t.Fatalf("layout moved: %q vs %q", on[0], off[0])
	}
	if h := ansi.Strip(HeaderOpts(ss, 30, "agents", true)); strings.Contains(h, "▲") || !strings.Contains(h, "✔1") {
		t.Fatalf("header %q", h)
	}
}

func TestCompactIsOneLinePerSession(t *testing.T) {
	ss := []model.Session{
		{BlockID: "a", State: model.Blocked, Project: "web", Topic: "one"},
		{BlockID: "b", State: model.Done, Project: "api", Topic: "two"},
	}
	lines, idx := RenderLinesOpts(ss, nil, 30, -1, ListOpts{Compact: true})
	p := plain(lines)
	if len(p) != 2 || !strings.Contains(p[0], "one") || !strings.Contains(p[1], "two") || idx[1] != "b" {
		t.Fatalf("lines %q idx %v", p, idx)
	}
}

func TestHideAgeAndProject(t *testing.T) {
	at := fixedNow(t)
	ss := []model.Session{{BlockID: "a", State: model.Done, Project: "web", Topic: "one", Since: at.Add(-3 * time.Minute)}}
	p := plain(must(RenderLinesOpts(ss, nil, 30, -1, ListOpts{HideAge: true, HideProject: true})))
	if len(p) != 1 || strings.Contains(p[0], "3m") || strings.Contains(strings.Join(p, ""), "web") {
		t.Fatalf("lines %q", p)
	}
}

func TestApplyColors(t *testing.T) {
	old := stateColor[model.Blocked]
	t.Cleanup(func() { ApplyColors(config.Default().Colors) })
	c := config.Default().Colors
	c.NeedsYou = "#ff0000"
	c.Text = "#112233"
	ApplyColors(c)
	if stateColor[model.Blocked] != "#ff0000" || old == "#ff0000" {
		t.Fatalf("color %v", stateColor[model.Blocked])
	}
	if got := topicHi.GetForeground(); got != lipgloss.Color("#112233") {
		t.Fatalf("selected topic ignored custom text color: %v", got)
	}
}

func TestAgeUnderAMinuteIsNow(t *testing.T) {
	at := fixedNow(t)
	ss := []model.Session{{BlockID: "a", State: model.Working, Topic: "t", Since: at.Add(-20 * time.Second)}}
	if p := plain(must(RenderLines(ss, nil, 30, -1))); !strings.HasSuffix(strings.TrimRight(p[0], " "), "now") {
		t.Fatalf("line %q", p[0])
	}
}

func TestCardShowsKindMsgAndSubagents(t *testing.T) {
	ss := []model.Session{
		{BlockID: "b", State: model.Blocked, Kind: "permission", Msg: "Allow bash", Project: "api", Topic: "Fix login", Subagents: 2},
		{BlockID: "w", State: model.Working, Msg: "ignored while working", Project: "web", Topic: "Build"},
	}
	lines, idx := RenderLines(ss, nil, 40, -1)
	p := plain(lines)
	if len(p) != 6 { // 3 lines for blocked + 1 blank + 2 lines for working
		t.Fatalf("lines (%d): %q", len(p), p)
	}
	if !strings.Contains(p[1], "api +2") || !strings.Contains(p[2], "permission: Allow bash") {
		t.Fatalf("blocked card: %q", p[:3])
	}
	if idx[2] != "b" {
		t.Fatalf("detail line idx %q, want b", idx[2])
	}
	if strings.Contains(strings.Join(p[4:], "\n"), "ignored while working") {
		t.Fatalf("working card should not render msg: %q", p[4:])
	}
	// Compact mode stays one line per session and shows subagent count inline.
	cp := plain(must(RenderLinesOpts(ss, nil, 40, -1, ListOpts{Compact: true})))
	if len(cp) != 2 || !strings.Contains(cp[0], "+2") {
		t.Fatalf("compact: %q", cp)
	}
}
