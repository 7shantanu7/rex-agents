package doctor

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"rex-mission-control/internal/rexcli"
)

const app = `{"clients":[{"client_id":"client:APP","info":{"kind":"app","label":"Mac"},"session_ids":["session:S"]}]}`

// existingBin is an executable guaranteed to exist on any machine (the test
// binary itself), so doctor tests do not depend on `rex` being installed.
func existingBin() string { return os.Args[0] }

func base() *rexcli.FakeRunner {
	return &rexcli.FakeRunner{Responses: map[string][]byte{
		"session ls --json":                []byte(`{"sessions":[{"session_id":"session:S","label":"w"}]}`),
		"hosts":                            []byte("LABEL  ENDPOINTS  SOURCE\n"),
		"client ls --json":                 []byte(app),
		"whoami --json":                    []byte(`{"session_id":"session:S"}`),
		"session inspect session:S --json": []byte(`{"session_id":"session:S","active_window_id":"window:W","windows":[]}`),
		"block ls -s session:S --json":     []byte(`{"blocks":[]}`),
	}}
}

func find(cs []Check, name string) Check {
	for _, c := range cs {
		if strings.Contains(c.Name, name) {
			return c
		}
	}
	return Check{Name: "missing " + name}
}

func TestDoctorRemoteControlOff(t *testing.T) {
	f := base()
	f.Errs = map[string]error{"-C client:APP do session.select session_id=session:S window_id=window:W": errors.New("rex -C client:APP do session.select: Remote Control is turned off on this device")}
	t.Setenv("REX_BLOCK", "block:X")
	c := find(Run(context.Background(), f, existingBin()), "Remote Control")
	if c.OK || !strings.Contains(c.Fix, "Settings") {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorRemoteControlOn(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:X")
	c := find(Run(context.Background(), base(), existingBin()), "Remote Control")
	if !c.OK {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorNoApp(t *testing.T) {
	f := base()
	f.Responses["client ls --json"] = []byte(`{"clients":[]}`)
	c := find(Run(context.Background(), f, existingBin()), "Rex app")
	if c.OK || c.Fix == "" {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorRexMissing(t *testing.T) {
	cs := Run(context.Background(), base(), "definitely-not-a-binary-xyz")
	if c := find(cs, "rex command"); c.OK {
		t.Fatalf("got %+v", c)
	}
}

// A slow host must not use up the time the later checks need.
func TestDoctorSlowHostDoesNotFailAppCheck(t *testing.T) {
	old := checkTimeout
	checkTimeout = 100 * time.Millisecond
	defer func() { checkTimeout = old }()
	f := base()
	f.Responses["hosts"] = []byte("LABEL  ENDPOINTS  SOURCE\nOracle_Server  ssh://u@h  stored\n")
	f.Hook = func(ctx context.Context, args []string) error {
		if args[0] == "-S" {
			<-ctx.Done()
		}
		return ctx.Err() // like the real rex: an expired context fails the call
	}
	t.Setenv("REX_BLOCK", "block:X")
	cs := Run(context.Background(), f, existingBin())
	if c := find(cs, "host Oracle_Server"); c.OK {
		t.Fatalf("slow host passed: %+v", c)
	}
	if c := find(cs, "Rex app"); !c.OK {
		t.Fatalf("app check failed after a slow host: %+v", c)
	}
}
