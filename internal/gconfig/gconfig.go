// Package gconfig is giraffe's global configuration directory, the one
// place a person's own settings live beside every repository they use:
// $XDG_CONFIG_HOME/giraffe, or ~/.config/giraffe when XDG_CONFIG_HOME
// is unset. It holds the extensions file, agents (a person's own coding agents, for `giraffe install`),
// installs.json (where giraffe put the skill), config (settings) and
// log/ (the usage log).
package gconfig

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Dir is the global configuration directory — "" if neither
// $XDG_CONFIG_HOME nor $HOME can be resolved.
func Dir() string {
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return filepath.Join(v, "giraffe")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "giraffe")
}

// Settings are the values of the `config` file.
type Settings struct {
	// Log is whether every invocation appends to the usage log. On unless `log = off` is set.
	Log bool
	// MapBytes is the budget of `giraffe map`, in bytes:
	// `map_bytes = N`, held between MinMapBytes and MaxMapBytes.
	MapBytes int
}

// DefaultMapBytes is the map's budget unless `map_bytes` says otherwise:
// some 1,500 tokens, the lower half of Aider's range for its repository
// map (1–4k tokens), since the map is read again on every turn of a
// session the way the rest of the context is. MaxMapBytes is under both
// agents' caps on what a hook may add — Claude Code saves a hook's output
// to a file past 10,000 characters and shows the agent a preview, and
// Codex spills past roughly 2,500 tokens — so a map is never cut by the
// agent. MinMapBytes leaves room for the header, the layout and a few
// declarations.
const (
	DefaultMapBytes = 6000
	MinMapBytes     = 1000
	MaxMapBytes     = 9500
)

// Load reads <dir>/config: one `key = value` per line, # starts a
// comment, unknown keys are ignored. A missing or unreadable file is
// the defaults — a setting that cannot be read never fails a command.
func Load(dir string) Settings {
	s := Settings{Log: true, MapBytes: DefaultMapBytes}
	if dir == "" {
		return s
	}
	f, err := os.Open(filepath.Join(dir, "config"))
	if err != nil {
		return s
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.ToLower(strings.TrimSpace(val))
		switch key {
		case "log":
			s.Log = !(val == "off" || val == "false" || val == "no" || val == "0")
		case "map_bytes":
			if n, err := strconv.Atoi(val); err == nil {
				s.MapBytes = min(max(n, MinMapBytes), MaxMapBytes)
			}
		}
	}
	return s
}
