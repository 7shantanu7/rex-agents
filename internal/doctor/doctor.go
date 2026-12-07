// Package doctor checks that everything mission needs is in place.
package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/rexcli"
)

// Check is one line of the report. Fix says what to do when OK is false.
type Check struct {
	Name string
	OK   bool
	Fix  string
}

// checkTimeout limits each check on its own.
var checkTimeout = 5 * time.Second

const remoteControlFix = "Turn on Remote Control in the Rex app (Settings > Remote Control). mission never changes this setting itself; jumping to a session needs it."

// Run performs every check. rexBin is the rex command to look for on PATH.
func Run(ctx context.Context, r rexcli.Runner, rexBin string) []Check {
	var cs []Check
	add := func(name string, ok bool, fix string) { cs = append(cs, Check{name, ok, fix}) }

	if _, err := exec.LookPath(rexBin); err != nil {
		add("rex command on PATH", false, "Install Rex from https://rex.superlogical.com and make sure `rex` is on your PATH.")
		return cs
	}
	add("rex command on PATH", true, "")

	// Each check gets its own time limit, so a slow host can't starve the rest.
	var cancels []context.CancelFunc
	defer func() {
		for _, c := range cancels {
			c()
		}
	}()
	fresh := func() context.Context {
		c, cancel := context.WithTimeout(ctx, checkTimeout)
		cancels = append(cancels, cancel)
		return c
	}
	local := rexcli.Client{R: r}
	if _, err := local.Sessions(fresh()); err != nil {
		add("local Rex server", false, fmt.Sprintf("Start Rex, then run `rex session ls`. Error: %v", err))
		return cs
	}
	add("local Rex server", true, "")

	hosts, err := rexcli.Hosts(fresh(), r)
	if err != nil {
		add("rex hosts", false, fmt.Sprintf("`rex hosts` failed, so only this machine is listed. Error: %v", err))
	}
	for _, h := range hosts {
		res := collect.CollectOne(ctx, r, h, checkTimeout)
		if res.Err != nil {
			add("host "+h, false, fmt.Sprintf("Can't reach %s through Rex: %v. Try `rex -S %s session ls`.", h, res.Err, h))
		} else {
			add("host "+h, true, "")
		}
	}

	clients, err := local.Clients(fresh())
	var app *rexcli.ClientInfo
	for i := range clients {
		if clients[i].Kind == "app" {
			app = &clients[i]
			break
		}
	}
	if err != nil || app == nil {
		add("Rex app connected", false, "Open the Rex app on this Mac. Jumping to a session goes through it.")
	} else {
		add("Rex app connected", true, "")
		cs = append(cs, remoteControl(fresh(), r, app.ID))
	}

	n := 0
	for _, res := range collect.CollectAll(ctx, r, checkTimeout, nil) {
		n += len(res.Sessions)
	}
	if n == 0 {
		add("Claude Code sessions found", false, "None are running in Rex right now. Start `claude` in a Rex pane and run `mission` again.")
	} else {
		add(fmt.Sprintf("Claude Code sessions found (%d)", n), true, "")
	}
	return cs
}

// remoteControl tries a harmless client action: showing the window this
// command already runs in.
func remoteControl(ctx context.Context, r rexcli.Runner, clientID string) Check {
	const name = "Remote Control in the Rex app"
	if os.Getenv("REX_BLOCK") == "" {
		return Check{name, false, "Not checked: run `mission doctor` from a Rex pane."}
	}
	out, err := r.Run(ctx, "whoami", "--json")
	var who struct {
		SessionID string `json:"session_id"`
	}
	if err != nil || json.Unmarshal(out, &who) != nil || who.SessionID == "" {
		return Check{name, false, "Not checked: `rex whoami` failed."}
	}
	out, err = r.Run(ctx, "session", "inspect", who.SessionID, "--json")
	var sess struct {
		Active string `json:"active_window_id"`
	}
	if err != nil || json.Unmarshal(out, &sess) != nil {
		return Check{name, false, "Not checked: `rex session inspect` failed."}
	}
	err = rexcli.Client{R: r}.SelectInApp(ctx, clientID, who.SessionID, sess.Active)
	if err == nil {
		return Check{name, true, ""}
	}
	if strings.Contains(strings.ToLower(err.Error()), "remote control") {
		return Check{name, false, remoteControlFix}
	}
	return Check{name, false, fmt.Sprintf("The app refused a test action: %v", err)}
}

// Print writes the report and returns whether every check passed.
func Print(w io.Writer, cs []Check) bool {
	all := true
	for _, c := range cs {
		mark := "✔"
		if !c.OK {
			mark, all = "✖", false
		}
		fmt.Fprintf(w, "%s %s\n", mark, c.Name)
		if c.Fix != "" {
			fmt.Fprintf(w, "    %s\n", c.Fix)
		}
	}
	return all
}
