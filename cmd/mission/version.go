package main

import (
	"runtime/debug"
	"strings"
)

// version is set at release time with -ldflags "-X main.version=v1.0.0".
var version = ""

// versionString is "mission VERSION": the release version, or else the git
// commit the binary was built from ("+dirty" when it had local changes).
func versionString() string {
	if version != "" {
		return "mission " + version
	}
	v := "dev"
	if info, ok := debug.ReadBuildInfo(); ok {
		var rev, dirty string
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				if s.Value == "true" {
					dirty = "+dirty"
				}
			}
		}
		if len(rev) > 7 {
			rev = rev[:7]
		}
		if rev != "" {
			v = "dev-" + rev + dirty
		}
	}
	return "mission " + strings.TrimSpace(v)
}
