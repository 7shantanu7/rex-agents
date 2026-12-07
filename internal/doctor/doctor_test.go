package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rex-mission-control/internal/rexcli"
)

const app = `{"clients":[{"client_id":"client:APP","info":{"kind":"app","label":"Mac"},"session_ids":["session:S"]}]}`

func base() *rexcli.FakeRunner {
	return &rexcli.FakeRunner{Responses: map[string][]byte{
		"session ls --json": []byte(`{"sessions":[{"session_id":"session:S","label":"w"}]}`),
		"hosts":             []byte("LABEL  ENDPOINTS  SOURCE\n"),
		"client ls --json":  []byte(app),
		"whoami --json":     []byte(`{"session_id":"session:S"}`),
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
	c := find(Run(context.Background(), f, "rex"), "Remote Control")
	if c.OK || !strings.Contains(c.Fix, "Settings") {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorRemoteControlOn(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:X")
	c := find(Run(context.Background(), base(), "rex"), "Remote Control")
	if !c.OK {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorNoApp(t *testing.T) {
	f := base()
	f.Responses["client ls --json"] = []byte(`{"clients":[]}`)
	c := find(Run(context.Background(), f, "rex"), "Rex app")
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
