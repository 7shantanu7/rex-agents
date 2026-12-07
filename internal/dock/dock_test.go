package dock

import (
	"context"
	"os"
	"strings"
	"testing"

	"rex-mission-control/internal/rexcli"
)

const sess = "session:01a24db4-f12f-7334-bc88-f1a958cfd62f"

func fake(t *testing.T) *rexcli.FakeRunner {
	b, err := os.ReadFile("testdata/inspect.json")
	if err != nil {
		t.Fatal(err)
	}
	return &rexcli.FakeRunner{Responses: map[string][]byte{"session inspect " + sess + " --json": b}}
}

func splits(f *rexcli.FakeRunner) [][]string {
	var out [][]string
	for _, c := range f.Calls {
		if c[0] == "split" {
			out = append(out, c)
		}
	}
	return out
}

func TestDockSkipsWindowsThatHaveOne(t *testing.T) {
	f := fake(t)
	f.Hook = func(_ context.Context, args []string) error {
		if args[0] == "split" {
			f.Responses[strings.Join(args, " ")] = []byte("block:NEW\n")
		}
		return nil
	}
	n, err := Dock(context.Background(), f, sess, "/bin/mission")
	if err != nil {
		t.Fatal(err)
	}
	s := splits(f)
	if n != 1 || len(s) != 1 {
		t.Fatalf("docked %d, splits %v", n, s)
	}
	got := strings.Join(s[0], " ")
	for _, want := range []string{"-b block:01a24db4-f12f-76b2-ba65-34defaa5b501", "--split=above", "--label mission", "--focus=false", "-- /bin/mission watch"} {
		if !strings.Contains(got, want) {
			t.Fatalf("split %q lacks %q", got, want)
		}
	}
}

func TestDockPicksTopOfRightmostColumn(t *testing.T) {
	l := node{Split: &split{
		Before: &node{Rect: []float64{0, 0, 0.5, 1}, BlockID: "left"},
		After: &node{Split: &split{
			Before: &node{Rect: []float64{0.5, 0, 0.5, 0.5}, BlockID: "right-top"},
			After:  &node{Rect: []float64{0.5, 0.5, 0.5, 0.5}, BlockID: "right-bottom"},
		}},
	}}
	if got := anchor(&l); got != "right-top" {
		t.Fatalf("got %q", got)
	}
}

func TestUndockClosesOnlyMissionPanes(t *testing.T) {
	f := fake(t)
	n, err := Undock(context.Background(), f, sess)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("closed %d", n)
	}
	last := f.Calls[len(f.Calls)-1]
	if strings.Join(last, " ") != "block close block:01a24e05-8fb6-7d84-b86c-1ce406ae2140" {
		t.Fatalf("calls %v", f.Calls)
	}
}
