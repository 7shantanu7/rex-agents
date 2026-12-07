package main

import (
	"flag"
	"reflect"
	"strings"
	"testing"
)

func TestParseArgsFlagsAfterSubcommand(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	pick := fs.Bool("pick", false, "")
	client := fs.String("client", "", "")
	jsonOut := fs.Bool("json", false, "")
	rest, err := parseArgs(fs, []string{"watch", "--pick", "go", "My topic", "--client", "client:X", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if !*pick || *client != "client:X" || !*jsonOut {
		t.Fatalf("flags not parsed: pick=%v client=%q json=%v", *pick, *client, *jsonOut)
	}
	if !reflect.DeepEqual(rest, []string{"watch", "go", "My topic"}) {
		t.Fatalf("rest %q", rest)
	}
}

func TestParseArgsDoubleDashStops(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.Bool("json", false, "")
	rest, err := parseArgs(fs, []string{"go", "--", "--json"})
	if err != nil || !reflect.DeepEqual(rest, []string{"go", "--json"}) {
		t.Fatalf("rest %q err %v", rest, err)
	}
}

func TestVersionString(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v1.2.3"
	if v := versionString(); v != "mission v1.2.3" {
		t.Fatalf("got %q", v)
	}
	version = ""
	if v := versionString(); !strings.HasPrefix(v, "mission ") || len(v) <= len("mission ") {
		t.Fatalf("got %q", v)
	}
}
