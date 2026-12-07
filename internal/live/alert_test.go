package live

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"rex-mission-control/internal/model"
)

func alertScript(t *testing.T) (path, log string) {
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	path = filepath.Join(dir, "alert")
	os.WriteFile(path, []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755)
	return
}

// readLog waits until the background alerts have written want lines (or 2s pass),
// then waits a little longer to catch any extra line that should not be there.
func readLog(t *testing.T, log string, want int) []string {
	var lines []string
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if lines = linesOf(log); len(lines) >= want {
			break
		}
	}
	time.Sleep(100 * time.Millisecond)
	return linesOf(log)
}

func linesOf(log string) []string {
	b, _ := os.ReadFile(log)
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func sess(state model.State) []model.Session {
	return []model.Session{{BlockID: "block:1", Host: "", State: state, Topic: "Fix login"}}
}

func TestAlerterSilentOnFirstObserve(t *testing.T) {
	p, log := alertScript(t)
	a := NewAlerter(p)
	a.Observe(sess(model.Done))
	if got := readLog(t, log, 0); len(got) != 0 {
		t.Fatalf("alerted on first look: %v", got)
	}
}

func TestAlerterFiresOnceOnTransition(t *testing.T) {
	p, log := alertScript(t)
	a := NewAlerter(p)
	a.Observe(sess(model.Working))
	a.Observe(sess(model.Done))
	a.Observe(sess(model.Done))
	a.Observe(sess(model.Working))
	a.Observe(sess(model.Blocked))
	got := readLog(t, log, 2)
	sort.Strings(got) // alerts run in the background, so finish order varies
	want := []string{"local done Fix login", "local needs you Fix login"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestAlerterMissingScriptIsSilent(t *testing.T) {
	a := NewAlerter(filepath.Join(t.TempDir(), "nope"))
	a.Observe(sess(model.Working))
	a.Observe(sess(model.Done)) // must not panic or error
}
