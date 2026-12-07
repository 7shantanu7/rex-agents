package live

import (
	"os"
	"os/exec"
	"strings"
	"sync"

	"rex-mission-control/internal/model"
)

// Alerter runs a user script once each time a session moves into done or
// needs-you. It stays silent on the first look at a session.
type Alerter struct {
	Path string
	mu   sync.Mutex
	last map[string]model.State
}

func NewAlerter(path string) *Alerter { return &Alerter{Path: path, last: map[string]model.State{}} }

func (a *Alerter) Observe(sessions []model.Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := make(map[string]model.State, len(sessions))
	for _, s := range sessions {
		key := s.Host + "|" + s.BlockID
		seen[key] = s.State
		prev, known := a.last[key]
		if known && prev != s.State && (s.State == model.Done || s.State == model.Blocked) {
			a.run(s)
		}
	}
	a.last = seen
}

// ObserveHost updates the known state for one host and alerts on transitions
// for that host without forgetting other hosts' sessions.
func (a *Alerter) ObserveHost(host string, sessions []model.Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	prefix := host + "|"
	seen := make(map[string]model.State, len(sessions))
	for _, s := range sessions {
		key := prefix + s.BlockID
		seen[key] = s.State
		prev, known := a.last[key]
		if known && prev != s.State && (s.State == model.Done || s.State == model.Blocked) {
			a.run(s)
		}
	}
	for k := range a.last {
		if strings.HasPrefix(k, prefix) {
			delete(a.last, k)
		}
	}
	for k, st := range seen {
		a.last[k] = st
	}
}

func (a *Alerter) run(s model.Session) {
	if a.Path == "" {
		return
	}
	if fi, err := os.Stat(a.Path); err != nil || fi.Mode()&0o111 == 0 {
		return
	}
	cmd := exec.Command(a.Path, s.HostName(), s.State.Label(), s.Topic)
	cmd.Env = append(os.Environ(),
		"MISSION_HOST="+s.HostName(),
		"MISSION_STATE="+s.State.Label(),
		"MISSION_TOPIC="+s.Topic,
		"MISSION_PROJECT="+s.Project,
		"MISSION_DIR="+s.Dir,
		"MISSION_BLOCK_ID="+s.BlockID,
		"MISSION_SESSION_ID="+s.SessionID,
		"MISSION_KIND="+s.Kind,
		"MISSION_MSG="+s.Msg,
	)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}
