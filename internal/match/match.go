// Package match finds one session by a name the user typed.
package match

import (
	"errors"
	"fmt"
	"strings"

	"rex-mission-control/internal/model"
)

var (
	ErrNoMatch   = errors.New("no session matches")
	ErrNoWaiting = errors.New("no session is waiting for you")
)

// AmbiguousError lists every session a name matched.
type AmbiguousError struct {
	Name    string
	Matches []model.Session
}

func (e *AmbiguousError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q matches %d sessions; be more specific:", e.Name, len(e.Matches))
	for _, s := range e.Matches {
		fmt.Fprintf(&b, "\n  %s  %s/%s: %s", ShortID(s.BlockID), s.HostName(), s.Project, s.Topic)
	}
	return b.String()
}

// ShortID is the last 12 characters of a block id, enough to tell panes
// apart and short enough to type.
func ShortID(blockID string) string {
	if len(blockID) <= 12 {
		return blockID
	}
	return blockID[len(blockID)-12:]
}

// Find matches, in order: an exact block or session id, or the end of a
// block id (6 characters or more, as ShortID prints), then a
// case-insensitive substring of the topic, then of the project.
// It never guesses: more than one match at a level is an error.
func Find(all []model.Session, name string) (model.Session, error) {
	low := strings.ToLower(name)
	levels := []func(model.Session) bool{
		func(s model.Session) bool {
			return s.BlockID == name || s.SessionID == name || (len(name) >= 6 && strings.HasSuffix(s.BlockID, name))
		},
		func(s model.Session) bool { return strings.Contains(strings.ToLower(s.Topic), low) },
		func(s model.Session) bool { return strings.Contains(strings.ToLower(s.Project), low) },
	}
	for _, match := range levels {
		var hits []model.Session
		for _, s := range all {
			if match(s) {
				hits = append(hits, s)
			}
		}
		switch len(hits) {
		case 0:
			continue
		case 1:
			return hits[0], nil
		default:
			return model.Session{}, &AmbiguousError{Name: name, Matches: hits}
		}
	}
	return model.Session{}, fmt.Errorf("%w %q", ErrNoMatch, name)
}

// Next picks the highest-priority session waiting for attention: Blocked
// ("needs you") first, then Done, then Error. Within a state, it prefers the
// session that has been waiting the longest (oldest non-zero Since).
func Next(all []model.Session) (model.Session, error) {
	for _, want := range []model.State{model.Blocked, model.Done, model.Error} {
		var best *model.Session
		for i := range all {
			s := &all[i]
			if s.State != want {
				continue
			}
			if best == nil || older(s, best) {
				best = s
			}
		}
		if best != nil {
			return *best, nil
		}
	}
	return model.Session{}, ErrNoWaiting
}

func older(a, b *model.Session) bool {
	if a.Since.IsZero() {
		return false
	}
	if b.Since.IsZero() {
		return true
	}
	return a.Since.Before(b.Since)
}
