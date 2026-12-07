// Package jump brings a session up in the Rex app.
package jump

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"rex-mission-control/internal/model"
	"rex-mission-control/internal/rexcli"
)

var ErrSeveralApps = errors.New("several Rex apps are connected; pass --client with one of their ids (see `rex client ls`)")

// RemoteJumpError means no Rex app is connected to the session's server.
type RemoteJumpError struct{ Host string }

func (e *RemoteJumpError) Error() string {
	return fmt.Sprintf("no Rex app is connected to %s; connect to it in the Rex app, then try again", e.Host)
}

// Go shows the session's tab in the Rex app and focuses its pane.
// The app is reached through its client on the session's own server: the
// Mac app is a separate client on each server it is connected to.
func Go(ctx context.Context, r rexcli.Runner, s model.Session, clientOverride string) error {
	c := rexcli.Client{R: r, Host: s.Host}
	id := clientOverride
	if id == "" {
		var err error
		if id, err = pickApp(ctx, r, c); err != nil {
			return err
		}
	}
	if err := c.SelectInApp(ctx, id, s.SessionID, s.WindowID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "remote control") {
			return fmt.Errorf("%w\nTurn on Remote Control in the Rex app: Settings > Remote Control. Run `mission doctor` for details", err)
		}
		return err
	}
	return focusSettled(ctx, r, c, s)
}

// settle is how long the app takes to apply session.select.
var settle = 150 * time.Millisecond

// focusSettled focuses the pane after the app has applied session.select,
// which resets the window's focus a moment after it is asked. It checks and
// re-focuses a few times; if the check itself fails, one focus is all it does.
func focusSettled(ctx context.Context, r rexcli.Runner, c rexcli.Client, s model.Session) error {
	for try := 0; try < 8; try++ {
		select {
		case <-time.After(settle):
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := c.Focus(ctx, s.BlockID); err != nil {
			return err
		}
		out, err := c.R.Run(ctx, prefix(c, "session", "inspect", s.SessionID, "--json")...)
		var v struct {
			Windows []struct {
				WindowID string `json:"window_id"`
				Focused  string `json:"focused_block_id"`
			} `json:"windows"`
		}
		if err != nil || json.Unmarshal(out, &v) != nil {
			return nil
		}
		for _, w := range v.Windows {
			if w.WindowID == s.WindowID && w.Focused == s.BlockID {
				return nil
			}
		}
	}
	return nil
}

func prefix(c rexcli.Client, args ...string) []string {
	if c.Host != "" {
		return append([]string{"-S", c.Host}, args...)
	}
	return args
}

func pickApp(ctx context.Context, r rexcli.Runner, c rexcli.Client) (string, error) {
	clients, err := c.Clients(ctx)
	if err != nil {
		return "", err
	}
	var apps []rexcli.ClientInfo
	for _, cl := range clients {
		if cl.Kind == "app" {
			apps = append(apps, cl)
		}
	}
	switch len(apps) {
	case 0:
		if c.Host != "" {
			return "", &RemoteJumpError{Host: c.Host}
		}
		return "", errors.New("no Rex app is connected; open the Rex app and try again")
	case 1:
		return apps[0].ID, nil
	}
	// Several apps: prefer the one showing the session this command runs in.
	if mine := callerSession(ctx, r); mine != "" {
		for _, a := range apps {
			for _, sid := range a.SessionIDs {
				if sid == mine {
					return a.ID, nil
				}
			}
		}
	}
	return "", ErrSeveralApps
}

// callerSession is the local Rex session this command runs in, or "".
func callerSession(ctx context.Context, r rexcli.Runner) string {
	if os.Getenv("REX_BLOCK") == "" {
		return ""
	}
	out, err := r.Run(ctx, "whoami", "--json")
	if err != nil {
		return ""
	}
	var v struct {
		SessionID string `json:"session_id"`
	}
	json.Unmarshal(out, &v)
	return v.SessionID
}
