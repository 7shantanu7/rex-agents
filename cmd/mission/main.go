// Command mission lists Claude Code sessions across Rex servers.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
	tea "github.com/charmbracelet/bubbletea"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/config"
	"rex-mission-control/internal/dock"
	"rex-mission-control/internal/doctor"
	"rex-mission-control/internal/hub"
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
  mission config         show the settings and where the file is
  mission config init    write a settings file to edit

Flags:
`

var (
	jsonOut = flag.Bool("json", false, "print JSON")
	timeout = flag.Duration("timeout", 5*time.Second, "time limit per host")
	client  = flag.String("client", "", "Rex app client id to jump with")
	pick    = flag.Bool("pick", false, "with watch: exit after one jump")
	session = flag.String("session", "", "with dock/undock: the Rex session (default: the one this runs in)")
)

func main() {
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage); flag.PrintDefaults() }
	args, err := parseArgs(flag.CommandLine, os.Args[1:])
	exitOn(err)
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	r := rexcli.ExecRunner{}
	ctx := context.Background()
	settings, settingsErr := config.Load(config.Path())
	if settingsErr != nil && arg(0) != "config" {
		fmt.Fprintln(os.Stderr, "mission: using the default settings:", settingsErr)
	}
	ui.ApplyColors(settings.Colors)

	switch cmd := arg(0); cmd {
	case "":
		res := collect.CollectAll(ctx, r, *timeout, settings.KeepHost)
		if *jsonOut {
			exitOn(ui.RenderJSON(os.Stdout, res))
			return
		}
		ui.RenderTable(os.Stdout, res, time.Now())
	case "watch":
		home, _ := os.UserHomeDir()
		lead := live.Lead(live.ExecStreamer{}, r, settings.KeepHost, live.LeadOptions{})
		app := ui.NewApp(ctx, ui.AppConfig{
			Source: func(ctx context.Context) <-chan collect.HostResult { return hub.Start(ctx, hub.Path(), lead) },
			Runner: r, Client: *client, Pick: *pick,
			AlertPath: filepath.Join(home, ".config", "rex-mission-control", "alert"),
			Settings:  settings, SettingsPath: config.Path(),
		})
		_, err := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
		app.Shutdown() // stop the rex events processes before exiting
		exitOn(err)
	case "dock", "undock":
		sid := *session
		if sid == "" {
			sid = mySession(ctx, r)
		}
		var n int
		var err error
		if cmd == "dock" {
			bin, _ := os.Executable()
			n, err = dock.Dock(ctx, r, sid, bin, settings.Dock.Width, settings.Dock.MaxShare)
		} else {
			n, err = dock.Undock(ctx, r, sid)
		}
		exitOn(err)
		fmt.Printf("%sed %d tab(s)\n", cmd, n)
	case "config":
		path := config.Path()
		switch arg(1) {
		case "init":
			exitOn(config.Init(path))
			fmt.Println("wrote", path)
		case "":
			fmt.Println("#", path)
			if settingsErr != nil {
				fmt.Println("# not used:", settingsErr)
				fmt.Println("# these are the defaults in use instead:")
			} else if _, err := os.Stat(path); err != nil {
				fmt.Println("# no file yet; these are the defaults. `mission config init` writes one to edit.")
			}
			exitOn(toml.NewEncoder(os.Stdout).Encode(settings))
		default:
			exitOn(fmt.Errorf("unknown config command %q: use `mission config` or `mission config init`", arg(1)))
		}
	case "doctor":
		if !doctor.Print(os.Stdout, doctor.Run(ctx, r, rexcli.RexPath())) {
			os.Exit(1)
		}
	case "go", "show":
		s := find(ctx, r, arg(1))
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
	s, err := match.Find(collect.Flatten(collect.CollectAll(ctx, r, *timeout, nil)), name)
	exitOn(err)
	return s
}

// mySession is the Rex session this command runs in.
func mySession(ctx context.Context, r rexcli.Runner) string {
	if os.Getenv("REX_BLOCK") == "" {
		exitOn(fmt.Errorf("run this inside a Rex pane"))
	}
	out, err := r.Run(ctx, "whoami", "--json")
	exitOn(err)
	var v struct {
		SessionID string `json:"session_id"`
	}
	exitOn(json.Unmarshal(out, &v))
	return v.SessionID
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "mission:", err)
		os.Exit(1)
	}
}
