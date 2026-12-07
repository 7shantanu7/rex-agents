// Package config reads mission's settings file. Every setting has a default,
// so the file is optional and may name only what it changes.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Template is the commented starter file `mission config init` writes. Its
// values are the defaults.
//
//go:embed template.toml
var Template string

type Config struct {
	List   List   `toml:"list"`
	Dock   Dock   `toml:"dock"`
	Hosts  Hosts  `toml:"hosts"`
	Colors Colors `toml:"colors"`
}

type List struct {
	Title          string `toml:"title"`
	Blink          bool   `toml:"blink"`
	BlinkMS        int    `toml:"blink_ms"`
	ShowAge        bool   `toml:"show_age"`
	ShowProject    bool   `toml:"show_project"`
	ShowIdle       bool   `toml:"show_idle"`
	Compact        bool   `toml:"compact"`
	EscQuits       bool   `toml:"esc_quits"`
	RefreshSeconds int    `toml:"refresh_seconds"`
}

type Dock struct {
	Width    float64 `toml:"width"`
	MaxShare float64 `toml:"max_share"`
}

type Hosts struct {
	IncludeRemote bool     `toml:"include_remote"`
	Skip          []string `toml:"skip"`
}

// Colors are 256-color numbers ("214") or hex ("#ffaf00").
type Colors struct {
	NeedsYou string `toml:"needs_you"`
	Done     string `toml:"done"`
	Working  string `toml:"working"`
	Idle     string `toml:"idle"`
	Error    string `toml:"error"`
	Accent   string `toml:"accent"`
	Dim      string `toml:"dim"`
	Text     string `toml:"text"`
}

func Default() Config {
	return Config{
		List:  List{Title: "agents", Blink: true, BlinkMS: 600, ShowAge: true, ShowProject: true, ShowIdle: true, RefreshSeconds: 30},
		Dock:  Dock{Width: 0.2, MaxShare: 0.5},
		Hosts: Hosts{IncludeRemote: true},
		Colors: Colors{
			NeedsYou: "214", Done: "114", Working: "75", Idle: "244", Error: "203",
			Accent: "141", Dim: "240", Text: "245",
		},
	}
}

// Path is $XDG_CONFIG_HOME/rex-mission-control/config.toml, or
// ~/.config/rex-mission-control/config.toml.
func Path() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "rex-mission-control", "config.toml")
}

// AlertPath is the executable alert hook next to the settings file.
func AlertPath() string {
	return filepath.Join(filepath.Dir(Path()), "alert")
}

// Load reads the file at path over the defaults. A missing file is not an
// error. A file that can't be used returns the defaults and an error that
// names the bad setting.
func Load(path string) (Config, error) {
	c := Default()
	md, err := toml.DecodeFile(path, &c)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	if extra := md.Undecoded(); len(extra) > 0 {
		names := make([]string, len(extra))
		for i, k := range extra {
			names[i] = k.String()
		}
		return Default(), fmt.Errorf("%s: unknown setting %s", path, strings.Join(names, ", "))
	}
	if err := c.check(); err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func validColor(s string) bool {
	if hexColor.MatchString(s) {
		return true
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && n <= 255
}

func (c Config) check() error {
	switch {
	case c.Dock.Width <= 0 || c.Dock.Width >= 1:
		return fmt.Errorf("dock.width must be between 0 and 1, like 0.2 (got %v)", c.Dock.Width)
	case c.Dock.MaxShare <= 0 || c.Dock.MaxShare >= 1:
		return fmt.Errorf("dock.max_share must be between 0 and 1, like 0.5 (got %v)", c.Dock.MaxShare)
	case c.List.BlinkMS < 200:
		return fmt.Errorf("list.blink_ms must be 200 or more (got %d)", c.List.BlinkMS)
	case c.List.RefreshSeconds < 5:
		return fmt.Errorf("list.refresh_seconds must be 5 or more (got %d)", c.List.RefreshSeconds)
	}
	for name, v := range map[string]string{
		"needs_you": c.Colors.NeedsYou, "done": c.Colors.Done, "working": c.Colors.Working, "idle": c.Colors.Idle,
		"error": c.Colors.Error, "accent": c.Colors.Accent, "dim": c.Colors.Dim, "text": c.Colors.Text,
	} {
		if !validColor(v) {
			return fmt.Errorf("colors.%s must be a number from 0 to 255 or #rrggbb (got %q)", name, v)
		}
	}
	return nil
}

// KeepHost reports whether a host's sessions are listed. "" is the local server.
func (c Config) KeepHost(host string) bool {
	if host == "" {
		return true
	}
	if !c.Hosts.IncludeRemote {
		return false
	}
	for _, s := range c.Hosts.Skip {
		if s == host {
			return false
		}
	}
	return true
}

func (c Config) Refresh() time.Duration    { return time.Duration(c.List.RefreshSeconds) * time.Second }
func (c Config) BlinkEvery() time.Duration { return time.Duration(c.List.BlinkMS) * time.Millisecond }

// Init writes Template to path, making its folder. It never overwrites.
func Init(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists; edit it, or delete it to start over", path)
		}
		return err
	}
	defer f.Close()
	_, err = f.WriteString(Template)
	return err
}
