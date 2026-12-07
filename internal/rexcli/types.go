package rexcli

import (
	"path"
	"strings"
	"time"
)

// SessionInfo is one entry of `rex session ls --json`.
type SessionInfo struct {
	ID    string `json:"session_id"`
	Label string `json:"label"`
}

// BlockInfo is one entry of `rex block ls --json`.
type BlockInfo struct {
	ID       string `json:"block_id"`
	WindowID string `json:"window_id"`
	Flavor   string `json:"flavor"`
	Label    string `json:"label"`
}

// StatusRecord is one Program Status Protocol record of a terminal.
type StatusRecord struct {
	ID           string
	State        string
	Kind         string
	App          string
	EffectiveApp string
	Msg          string
	UpdatedAt    time.Time
	OwnerPID     int
	OwnerName    string
}

// ClientInfo is one entry of `rex client ls --json`.
type ClientInfo struct {
	ID         string
	Label      string
	Kind       string
	SessionIDs []string
}

type owner struct {
	PID         int    `json:"pid"`
	Name        string `json:"name"`
	Cwd         string `json:"cwd"`
	Argv0       string `json:"argv0"`
	InvokedPath string `json:"invoked_path"`
}

// program is the process's name, or "claude" when it was started as claude
// but names itself otherwise (on Linux, Claude Code takes its version number
// as its process name).
func (o owner) program() string {
	if strings.HasPrefix(o.Name, "claude") {
		return o.Name
	}
	for _, p := range []string{o.InvokedPath, o.Argv0} {
		if path.Base(p) == "claude" {
			return "claude"
		}
	}
	return o.Name
}

type rawStatus struct {
	Records jsonList[rawRecord] `json:"records"`
}

type rawRecord struct {
	ID           string    `json:"id"`
	State        string    `json:"state"`
	Kind         *string   `json:"kind"`
	App          string    `json:"app"`
	EffectiveApp string    `json:"effective_app"`
	Msg          string    `json:"msg"`
	UpdatedAt    time.Time `json:"updated_at"`
	Owner        owner     `json:"owner"`
}

func (v rawStatus) records() []StatusRecord {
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
	return recs
}

type rawClients struct {
	Clients []struct {
		ID   string `json:"client_id"`
		Info struct {
			Kind  string `json:"kind"`
			Label string `json:"label"`
		} `json:"info"`
		SessionIDs []string `json:"session_ids"`
	} `json:"clients"`
}
