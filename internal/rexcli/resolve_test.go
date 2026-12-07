package rexcli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRexPathFallsBackToRexServerApp(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	t.Setenv("REX_BIN", "")
	if got := RexPath(); got != bin {
		t.Fatalf("got %q", got)
	}
}

func TestRexPathPrefersEnv(t *testing.T) {
	t.Setenv("REX_BIN", "/custom/rex")
	if got := RexPath(); got != "/custom/rex" {
		t.Fatalf("got %q", got)
	}
}
