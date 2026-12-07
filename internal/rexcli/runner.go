// Package rexcli wraps the rex command-line tool. Every other package talks
// to Rex through a Runner, so tests can replay recorded output.
package rexcli

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// Runner runs the rex CLI with the given arguments and returns its stdout.
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// ExecRunner runs the real rex binary.
type ExecRunner struct{ Bin string }

func (e ExecRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	bin := e.Bin
	if bin == "" {
		bin = RexPath()
	}
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msg := strings.TrimSpace(errb.String())
		msg = strings.TrimPrefix(msg, "Error: ")
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("rex %s: %s", shortArgs(args), msg)
	}
	return out.Bytes(), nil
}

// FakeRunner replays recorded output keyed by the space-joined arguments.
// A call with no recorded response returns an error. Calls are recorded in order.
type FakeRunner struct {
	Responses map[string][]byte
	Errs      map[string]error
	// Hook, when set, runs before the lookup and may block (for timeout tests).
	Hook func(ctx context.Context, args []string) error
	// Handler, when set, may answer a call itself (handled=true) before the
	// recorded responses are looked up.
	Handler func(args []string) (out []byte, err error, handled bool)
	mu      sync.Mutex
	Calls   [][]string
}

func (f *FakeRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.Calls = append(f.Calls, append([]string(nil), args...))
	f.mu.Unlock()
	if f.Hook != nil {
		if err := f.Hook(ctx, args); err != nil {
			return nil, err
		}
	}
	if f.Handler != nil {
		if out, err, ok := f.Handler(args); ok {
			return out, err
		}
	}
	key := strings.Join(args, " ")
	if err, ok := f.Errs[key]; ok {
		return nil, err
	}
	if out, ok := f.Responses[key]; ok {
		return out, nil
	}
	if isAction(args) {
		return nil, nil
	}
	return nil, fmt.Errorf("fake: no response for %q", key)
}

// isAction reports whether a call is a command with no output worth recording
// (focus, client actions), so tests need not list an empty response for it.
func isAction(args []string) bool {
	s := " " + strings.Join(args, " ") + " "
	return strings.Contains(s, " block focus ") || strings.Contains(s, " block close ") || strings.Contains(s, " do ")
}

// shortArgs joins the arguments for an error message, writing a multi-line
// argument (a script) as "SCRIPT".
func shortArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.Contains(a, "\n") {
			a = "SCRIPT"
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}
