package ui

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/model"
)

func TestRenderTableOffline(t *testing.T) {
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC)
	res := []collect.HostResult{
		{Host: "", Sessions: []model.Session{{State: model.Blocked, Project: "api", Topic: "Fix login", Since: now.Add(-90 * time.Second)}}},
		{Host: "Oracle_Server", Err: errors.New("context deadline exceeded")},
	}
	var b bytes.Buffer
	RenderTable(&b, res, now)
	want := "HOST   STATE        AGE  PROJECT  TOPIC\n" +
		"local  ▲ needs you  1m   api      Fix login\n" +
		"Oracle_Server offline: context deadline exceeded\n"
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestRenderTableShowsKindMsgAndSubagents(t *testing.T) {
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC)
	res := []collect.HostResult{
		{Host: "", Sessions: []model.Session{{
			State: model.Blocked, Kind: "permission", Msg: "Allow bash",
			Project: "api", Topic: "Fix login", Subagents: 2, Since: now.Add(-2 * time.Minute),
		}}},
	}
	var b bytes.Buffer
	RenderTable(&b, res, now)
	want := "HOST   STATE                     AGE  PROJECT  TOPIC\n" +
		"local  ▲ needs you (permission)  2m   api +2   Fix login — Allow bash\n"
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestAge(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		d    time.Duration
		want string
	}{{5 * time.Second, "5s"}, {90 * time.Second, "1m"}, {3 * time.Hour, "3h"}, {50 * time.Hour, "2d"}} {
		if got := Age(now.Add(-c.d), now); got != c.want {
			t.Fatalf("%v: got %q want %q", c.d, got, c.want)
		}
	}
}
