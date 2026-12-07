package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"rex-mission-control/internal/model"
)

func TestListLineTruncatesWide(t *testing.T) {
	ss := []model.Session{{State: model.Working, Project: "api", Topic: strings.Repeat("修", 40)}}
	lines, _ := RenderLines(ss, nil, 30, -1)
	if len(lines) != 1 {
		t.Fatalf("lines %q", lines)
	}
	if w := lipgloss.Width(lines[0]); w > 30 {
		t.Fatalf("width %d > 30: %q", w, lines[0])
	}
}

func TestListGroupsInStateOrder(t *testing.T) {
	ss := []model.Session{
		{BlockID: "i", State: model.Idle, Topic: "resting"},
		{BlockID: "w", State: model.Working, Project: "api", Topic: "building"},
		{BlockID: "b", State: model.Blocked, Project: "web", Topic: "asks"},
	}
	lines, idx := RenderLines(ss, nil, 80, -1)
	plain := strings.Join(lines, "\n")
	bi, wi, ii := strings.Index(plain, "asks"), strings.Index(plain, "building"), strings.Index(plain, "resting")
	if !(bi < wi && wi < ii) {
		t.Fatalf("order wrong:\n%s", plain)
	}
	if idx[0] != "b" || idx[2] != "i" {
		t.Fatalf("row index %v", idx)
	}
}

func TestListShowsHostForRemoteOnly(t *testing.T) {
	ss := []model.Session{
		{State: model.Done, Project: "infra", Topic: "deploy", Host: "Oracle_Server"},
		{State: model.Done, Project: "web", Topic: "login"},
	}
	lines, _ := RenderLines(ss, nil, 80, -1)
	if !strings.Contains(lines[0]+lines[1], "@Oracle_Server") || strings.Contains(lines[0]+lines[1], "@local") {
		t.Fatalf("lines %q", lines)
	}
}

func TestListOfflineHostLine(t *testing.T) {
	lines, idx := RenderLines(nil, map[string]error{"Oracle_Server": errors.New("timeout")}, 80, -1)
	if len(lines) != 1 || !strings.Contains(lines[0], "Oracle_Server offline") || idx[0] != "" {
		t.Fatalf("lines %q idx %v", lines, idx)
	}
}

func TestListEmpty(t *testing.T) {
	lines, _ := RenderLines(nil, nil, 80, -1)
	if len(lines) != 1 || !strings.Contains(lines[0], "No Claude Code sessions") {
		t.Fatalf("lines %q", lines)
	}
}
