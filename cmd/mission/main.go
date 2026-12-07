// Command mission lists Claude Code sessions across Rex servers.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/jump"
	"rex-mission-control/internal/live"
	"rex-mission-control/internal/match"
	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
	"rex-mission-control/internal/ui"
)

const usage = `mission: every Claude Code session on every Rex server

Usage:
  mission [--json]       list sessions
  mission watch          live list
  mission go NAME        jump to a session
  mission show NAME      print a session's screen
  mission dock|undock    add or remove the list pane in every tab
  mission doctor         check the setup

Flags:
`

var (
	jsonOut = flag.Bool("json", false, "print JSON")
	timeout = flag.Duration("timeout", 5*time.Second, "time limit per host")
	client  = flag.String("client", "", "Rex app client id to jump with")
	pick    = flag.Bool("pick", false, "with watch: exit after one jump")
)

func main() {
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage); flag.PrintDefaults() }
	flag.Parse()
	r := rexcli.ExecRunner{}
	ctx := context.Background()

	switch cmd := flag.Arg(0); cmd {
	case "":
		res := collect.CollectAll(ctx, r, *timeout)
		if *jsonOut {
			exitOn(ui.RenderJSON(os.Stdout, res))
			return
		}
		ui.RenderTable(os.Stdout, res, time.Now())
	case "watch":
		home, _ := os.UserHomeDir()
		app := ui.NewApp(ctx, ui.AppConfig{
			Runner: r, Streamer: live.ExecStreamer{}, Timeout: *timeout, Client: *client, Pick: *pick,
			AlertPath: filepath.Join(home, ".config", "rex-mission-control", "alert"),
		})
		_, err := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
		exitOn(err)
	case "go", "show":
		s := find(ctx, r, flag.Arg(1))
		if cmd == "go" {
			exitOn(jump.Go(ctx, r, s, *client))
			return
		}
		out, err := rexcli.Client{R: r, Host: s.Host}.Capture(ctx, s.BlockID)
		exitOn(err)
		fmt.Print(out)
	default:
		fmt.Fprintf(os.Stderr, "mission: unknown command %q\n\n", cmd)
		flag.Usage()
		os.Exit(2)
	}
}

// find collects every host and matches NAME to exactly one session.
func find(ctx context.Context, r rexcli.Runner, name string) model.Session {
	if name == "" {
		exitOn(fmt.Errorf("give a session name: part of its topic or project, or its id"))
	}
	s, err := match.Find(collect.Flatten(collect.CollectAll(ctx, r, *timeout)), name)
	exitOn(err)
	return s
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "mission:", err)
		os.Exit(1)
	}
}
