package live

import (
	"os"
	"os/exec"

	"rex-mission-control/internal/model"
)

// Alerter runs a user script once each time a session moves into done or
// needs-you. It stays silent on the first look at a session.
type Alerter struct {
	Path string
	last map[string]model.State
}

func NewAlerter(path string) *Alerter { return &Alerter{Path: path, last: map[string]model.State{}} }

func (a *Alerter) Observe(sessions []model.Session) {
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

func (a *Alerter) run(s model.Session) {
	if fi, err := os.Stat(a.Path); err != nil || fi.Mode()&0o111 == 0 {
		return
	}
	cmd := exec.Command(a.Path, s.HostName(), s.State.Label(), s.Topic)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}
