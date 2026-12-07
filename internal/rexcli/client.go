package rexcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
