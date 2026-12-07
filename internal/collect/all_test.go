package collect

import (
	"context"
	"errors"
	"testing"
	"time"

	"rex-mission-control/internal/model"
)

func TestCollectAllSlowHostTimesOut(t *testing.T) {
	f := hostFake()
	f.Responses["hosts"] = []byte("LABEL          ENDPOINTS                  SOURCE\nOracle_Server  ssh://u@h  stored\n")
	f.Hook = func(ctx context.Context, args []string) error {
		if len(args) > 1 && args[0] == "-S" {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	start := time.Now()
	res := CollectAll(context.Background(), f, 100*time.Millisecond, nil)
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Fatalf("took %v", d)
	}
	if len(res) != 2 || res[0].Host != "" || len(res[0].Sessions) != 1 || res[0].Err != nil {
		t.Fatalf("local result wrong: %+v", res)
	}
	if res[1].Host != "Oracle_Server" || !errors.Is(res[1].Err, context.DeadlineExceeded) {
		t.Fatalf("remote result wrong: %+v", res[1])
	}
}

func TestCollectAllNoHostsCommand(t *testing.T) {
	f := hostFake() // no "hosts" response: rex hosts failing must not lose local sessions
	res := CollectAll(context.Background(), f, time.Second, nil)
	if len(res) != 1 || len(res[0].Sessions) != 1 {
		t.Fatalf("got %+v", res)
	}
}

func TestSortSessionsGroupOrder(t *testing.T) {
	now := time.Now()
	ss := []model.Session{
		{Topic: "idle", State: model.Idle, Since: now},
		{Topic: "work-b", State: model.Working, Project: "b", Since: now},
		{Topic: "work-a-old", State: model.Working, Project: "a", Since: now.Add(-time.Hour)},
		{Topic: "work-a-new", State: model.Working, Project: "a", Since: now},
		{Topic: "blocked", State: model.Blocked, Since: now},
	}
	SortSessions(ss)
	want := []string{"blocked", "work-a-new", "work-a-old", "work-b", "idle"}
	for i, w := range want {
		if ss[i].Topic != w {
			t.Fatalf("pos %d: got %q, order %v", i, ss[i].Topic, ss)
		}
	}
}

func TestCollectAllSkipsHosts(t *testing.T) {
	f := hostFake()
	f.Responses["hosts"] = []byte("LABEL          ENDPOINTS                  SOURCE\nOracle_Server  ssh://u@h  stored\n")
	res := CollectAll(context.Background(), f, time.Second, func(h string) bool { return h == "" })
	if len(res) != 1 || res[0].Host != "" {
		t.Fatalf("got %+v", res)
	}
	for _, c := range f.Calls {
		if len(c) > 0 && c[0] == "-S" {
			t.Fatalf("called a skipped host: %v", c)
		}
	}
}
