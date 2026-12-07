package rexcli

import (
	"os"
	"os/exec"
	"path/filepath"
)

// RexPath finds the rex command: $REX_BIN, then PATH, then where the Rex
// app keeps it on macOS. The last matters when Rex itself runs mission (the
// Lua shortcut), because the server's environment may not have rex on PATH.
func RexPath() string {
	if p := os.Getenv("REX_BIN"); p != "" {
		return p
	}
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, "Library", "Application Support", "com.superlogical.rex",
			"RexServer", "Versions", "Current", "Rex Server.app", "Contents", "MacOS", "rex")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "rex"
}
