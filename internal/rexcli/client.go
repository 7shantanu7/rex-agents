package rexcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Client talks to one Rex server. Host "" is the local server; any other
// value is a label from `rex hosts`, passed as -S.
type Client struct {
	R    Runner
	Host string
}

func (c Client) run(ctx context.Context, args ...string) ([]byte, error) {
	if c.Host != "" {
		args = append([]string{"-S", c.Host}, args...)
	}
	return c.R.Run(ctx, args...)
}

func (c Client) json(ctx context.Context, v any, args ...string) error {
	out, err := c.run(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("rex %s: bad JSON: %w", strings.Join(args, " "), err)
	}
	return nil
}

func (c Client) Sessions(ctx context.Context) ([]SessionInfo, error) {
	var v struct {
		Sessions []SessionInfo `json:"sessions"`
	}
	err := c.json(ctx, &v, "session", "ls", "--json")
	return v.Sessions, err
}

func (c Client) Blocks(ctx context.Context, sessionID string) ([]BlockInfo, error) {
	var v struct {
		Blocks []BlockInfo `json:"blocks"`
	}
	err := c.json(ctx, &v, "block", "ls", "-s", sessionID, "--json")
	return v.Blocks, err
}

// Title returns the terminal's title and the name of the process that set it.
func (c Client) Title(ctx context.Context, blockID string) (title, ownerName string, err error) {
	var v struct {
		Title string `json:"title"`
		Owner owner  `json:"owner"`
	}
	err = c.json(ctx, &v, "block", "call", "-b", blockID, "title")
	return v.Title, v.Owner.Name, err
}

// Pwd returns the terminal's working directory as a plain path.
func (c Client) Pwd(ctx context.Context, blockID string) (string, error) {
	var v struct {
		Pwd string `json:"pwd"`
	}
	if err := c.json(ctx, &v, "block", "call", "-b", blockID, "pwd"); err != nil {
		return "", err
	}
	if u, err := url.Parse(v.Pwd); err == nil && u.Scheme == "file" {
		return u.Path, nil
	}
	return v.Pwd, nil
}

func (c Client) ProgramStatus(ctx context.Context, blockID string) ([]StatusRecord, error) {
	var v rawStatus
	if err := c.json(ctx, &v, "block", "call", "-b", blockID, "program_status"); err != nil {
		return nil, err
	}
	recs := make([]StatusRecord, 0, len(v.Records))
	for _, r := range v.Records {
		kind := ""
		if r.Kind != nil {
			kind = *r.Kind
		}
		recs = append(recs, StatusRecord{
			ID: r.ID, State: r.State, Kind: kind, App: r.App, EffectiveApp: r.EffectiveApp,
			Msg: r.Msg, UpdatedAt: r.UpdatedAt, OwnerPID: r.Owner.PID, OwnerName: r.Owner.Name,
		})
	}
	return recs, nil
}

func (c Client) Capture(ctx context.Context, blockID string) (string, error) {
	out, err := c.run(ctx, "block", "capture", "-b", blockID)
	return string(out), err
}

func (c Client) Focus(ctx context.Context, blockID string) error {
	_, err := c.run(ctx, "block", "focus", blockID)
	return err
}

// SelectInApp asks a connected Rex app to show a session and window.
func (c Client) SelectInApp(ctx context.Context, clientID, sessionID, windowID string) error {
	_, err := c.run(ctx, "-C", clientID, "do", "session.select", "session_id="+sessionID, "window_id="+windowID)
	return err
}

func (c Client) Clients(ctx context.Context) ([]ClientInfo, error) {
	var v rawClients
	if err := c.json(ctx, &v, "client", "ls", "--json"); err != nil {
		return nil, err
	}
	out := make([]ClientInfo, 0, len(v.Clients))
	for _, cl := range v.Clients {
		out = append(out, ClientInfo{ID: cl.ID, Label: cl.Info.Label, Kind: cl.Info.Kind, SessionIDs: cl.SessionIDs})
	}
	return out, nil
}

// Hosts returns the labels from `rex hosts`, skipping the header line.
func Hosts(ctx context.Context, r Runner) ([]string, error) {
	out, err := r.Run(ctx, "hosts")
	if err != nil {
		return nil, err
	}
	var hosts []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	first := true
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if first {
			first = false
			if len(f) > 0 && f[0] == "LABEL" {
				continue
			}
		}
		if len(f) > 0 {
			hosts = append(hosts, f[0])
		}
	}
	return hosts, sc.Err()
}

// Foreground returns the name and working folder of the terminal's
// foreground process right now.
func (c Client) Foreground(ctx context.Context, blockID string) (name, cwd string, err error) {
	var v struct {
		Foreground owner `json:"foreground"`
	}
	err = c.json(ctx, &v, "block", "call", "-b", blockID, "process")
	return v.Foreground.Name, v.Foreground.Cwd, err
}
