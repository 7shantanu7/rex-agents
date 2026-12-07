package main

import (
	"flag"
	"reflect"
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
