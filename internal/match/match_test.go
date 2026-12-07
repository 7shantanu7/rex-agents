package match

import (
	"errors"
	"strings"
	"testing"

	"rex-mission-control/internal/model"
)

var all = []model.Session{
	{Host: "", BlockID: "block:1", SessionID: "session:A", Project: "web", Topic: "Fix the API login"},
	{Host: "Oracle_Server", BlockID: "block:2", SessionID: "session:B", Project: "infra", Topic: "API rate limits"},
	{Host: "", BlockID: "block:3", SessionID: "session:A", Project: "resume", Topic: "Tailor resume"},
}

func TestFindAmbiguous(t *testing.T) {
	_, err := Find(all, "api")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || len(amb.Matches) != 2 {
		t.Fatalf("got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "local/web: Fix the API login") || !strings.Contains(msg, "Oracle_Server/infra: API rate limits") {
		t.Fatalf("message %q", msg)
	}
}

func TestFindExactIDWins(t *testing.T) {
	got, err := Find(all, "block:2")
	if err != nil || got.BlockID != "block:2" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestFindTopicCaseInsensitive(t *testing.T) {
	got, err := Find(all, "TAILOR")
	if err != nil || got.BlockID != "block:3" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestFindProjectWhenNoTopicMatches(t *testing.T) {
	got, err := Find(all, "infra")
	if err != nil || got.BlockID != "block:2" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestFindNoMatch(t *testing.T) {
	if _, err := Find(all, "zzz"); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("got %v", err)
	}
}
