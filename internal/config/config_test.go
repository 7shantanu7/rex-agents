package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMissingFileGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, Default()) {
		t.Fatalf("got %+v", c)
	}
}

func TestDefaults(t *testing.T) {
	d := Default()
	if !d.List.Blink || d.List.BlinkMS != 600 || !d.List.ShowAge || !d.List.ShowProject || !d.List.ShowIdle ||
		d.List.Compact || d.List.EscQuits || d.List.RefreshSeconds != 30 || d.List.Title != "agents" {
		t.Fatalf("list %+v", d.List)
	}
	if d.Dock.Width != 0.2 || d.Dock.MaxShare != 0.5 || !d.Hosts.IncludeRemote || len(d.Hosts.Skip) != 0 {
		t.Fatalf("dock %+v hosts %+v", d.Dock, d.Hosts)
	}
	if d.Colors.NeedsYou != "214" || d.Colors.Accent != "141" {
		t.Fatalf("colors %+v", d.Colors)
	}
}

// A file sets only what it names; everything else keeps its default.
func TestPartialFileKeepsOtherDefaults(t *testing.T) {
	c, err := Load(write(t, "[list]\nblink = false\n\n[colors]\nneeds_you = \"#ff5f87\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.List.Blink || c.Colors.NeedsYou != "#ff5f87" || !c.List.ShowAge || c.Colors.Done != "114" || c.Dock.Width != 0.2 {
		t.Fatalf("got %+v", c)
	}
}

func TestBadValuesAreRejectedByName(t *testing.T) {
	for body, want := range map[string]string{
		"[dock]\nwidth = 1.5\n":             "dock.width",
		"[dock]\nmax_share = 0\n":           "dock.max_share",
		"[list]\nblink_ms = 10\n":           "list.blink_ms",
		"[list]\nrefresh_seconds = 1\n":     "list.refresh_seconds",
		"[colors]\ndone = \"chartreuse\"\n": "colors.done",
		"[list]\nblnk = true\n":             "list.blnk",
		"[list\n":                           "config.toml",
	} {
		_, err := Load(write(t, body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: err %v, want it to name %s", body, err, want)
		}
	}
}

// A bad file still gives usable settings: the defaults.
func TestBadFileFallsBackToDefaults(t *testing.T) {
	c, err := Load(write(t, "[dock]\nwidth = 7\n"))
	if err == nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("got %+v %v", c, err)
	}
}

func TestTemplateLoadsAsDefaults(t *testing.T) {
	c, err := Load(write(t, Template))
	if err != nil {
		t.Fatal(err)
	}
	if c.List != Default().List || c.Dock != Default().Dock || c.Colors != Default().Colors || !c.Hosts.IncludeRemote {
		t.Fatalf("template differs from defaults: %+v", c)
	}
}

func TestKeepHost(t *testing.T) {
	c := Default()
	c.Hosts.Skip = []string{"Lab"}
	if !c.KeepHost("") || !c.KeepHost("Oracle_Server") || c.KeepHost("Lab") {
		t.Fatal("skip list")
	}
	c.Hosts.IncludeRemote = false
	if !c.KeepHost("") || c.KeepHost("Oracle_Server") {
		t.Fatal("include_remote = false must keep only the local server")
	}
}

func TestDurations(t *testing.T) {
	c := Default()
	if c.Refresh() != 30*time.Second || c.BlinkEvery() != 600*time.Millisecond {
		t.Fatalf("%v %v", c.Refresh(), c.BlinkEvery())
	}
}

func TestPathFollowsXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x")
	if p := Path(); p != "/x/rex-mission-control/config.toml" {
		t.Fatalf("path %q", p)
	}
	if p := AlertPath(); p != "/x/rex-mission-control/alert" {
		t.Fatalf("alert path %q", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/h")
	if p := Path(); p != "/h/.config/rex-mission-control/config.toml" {
		t.Fatalf("path %q", p)
	}
	if p := AlertPath(); p != "/h/.config/rex-mission-control/alert" {
		t.Fatalf("alert path %q", p)
	}
}

func TestInitWritesTemplateOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.toml")
	if err := Init(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != Template {
		t.Fatal("template not written")
	}
	os.WriteFile(p, []byte("[list]\nblink = false\n"), 0o644)
	if err := Init(p); err == nil {
		t.Fatal("Init overwrote an existing file")
	}
	b, _ = os.ReadFile(p)
	if !strings.Contains(string(b), "blink = false") {
		t.Fatal("existing file changed")
	}
}
