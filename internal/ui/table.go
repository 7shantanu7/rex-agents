// Package ui renders sessions as a table and as a live list.
package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"rex-mission-control/internal/collect"
	"rex-mission-control/internal/model"
)

// Age formats how long ago t was: 5s, 1m, 3h, 2d.
func Age(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// RenderTable writes one row per session across all hosts, then one line per offline host.
func RenderTable(w io.Writer, res []collect.HostResult, now time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "HOST\tSTATE\tAGE\tPROJECT\tTOPIC")
	for _, s := range collect.Flatten(res) {
		st := fmt.Sprintf("%s %s", s.State.Mark(), s.State.Label())
		if s.State == model.Blocked && s.Kind != "" {
			st += " (" + s.Kind + ")"
		}
		proj := s.Project
		if s.Subagents > 0 {
			if proj != "" {
				proj += fmt.Sprintf(" +%d", s.Subagents)
			} else {
				proj = fmt.Sprintf("+%d", s.Subagents)
			}
		}
		topic := s.Topic
		if (s.State == model.Blocked || s.State == model.Error) && s.Msg != "" {
			if topic != "" {
				topic += " — " + s.Msg
			} else {
				topic = s.Msg
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.HostName(), st, Age(s.Since, now), proj, topic)
	}
	tw.Flush()
	for _, r := range res {
		if r.Err != nil {
			fmt.Fprintf(w, "%s offline: %v\n", hostLabel(r.Host), r.Err)
		}
	}
}

func hostLabel(h string) string {
	if h == "" {
		return "local"
	}
	return h
}

// RenderJSON writes {"sessions": [...], "offline": [{host, error}]}.
func RenderJSON(w io.Writer, res []collect.HostResult) error {
	type off struct {
		Host  string `json:"host"`
		Error string `json:"error"`
	}
	out := struct {
		Sessions any   `json:"sessions"`
		Offline  []off `json:"offline"`
	}{Sessions: []struct{}{}, Offline: []off{}}
	if ss := collect.Flatten(res); len(ss) > 0 {
		out.Sessions = ss
	}
	for _, r := range res {
		if r.Err != nil {
			out.Offline = append(out.Offline, off{hostLabel(r.Host), r.Err.Error()})
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
