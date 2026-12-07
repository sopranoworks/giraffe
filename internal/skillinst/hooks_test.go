package skillinst

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cmdA = "/opt/a/giraffe map"

// settings is a Claude Code settings file a person wrote: keys in their
// own order, a hook of their own with && in it, and a SessionStart group
// of their own.
const settings = `{
  "permissions": {
    "allow": [
      "Bash(go test:*)"
    ]
  },
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "check && log <cmd>"
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          {
            "type": "command",
            "command": "echo hello"
          }
        ]
      }
    ]
  },
  "model": "opus"
}
`

func (f *fixture) hookEnv(answers, command string) *Env {
	e := f.env(answers, skillText)
	e.Command = command
	return e
}

// TestInstall_AddsTheHook_KeepingTheRest: install --experimental hook
// adds one SessionStart group running giraffe map to Claude Code's
// settings and to Codex's hooks.json, shows it before writing, records
// it, and changes nothing else in the person's file — keys, their
// order, their hooks and their characters stay as they were.
func TestInstall_AddsTheHook_KeepingTheRest(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte(settings), 0o644)

	if c := Install(f.hookEnv("y\n", cmdA), Options{Experimental: Experiments{Hook: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	out := f.out.String()
	for _, want := range []string{"giraffe will add a session-start hook to " + cs, `"matcher": "startup|resume|clear|compact"`, `"command": "/opt/a/giraffe map"`, "open /hooks in Codex"} {
		if !strings.Contains(out, want) {
			t.Errorf("install did not show %q:\n%s", want, out)
		}
	}
	b, _ := os.ReadFile(cs)
	got := string(b)
	// Everything the person wrote is still there, as written, in order.
	keep := strings.TrimSuffix(settings, "\n")
	before, after, _ := strings.Cut(keep, `            "command": "echo hello"
          }
        ]
      }`)
	if !strings.HasPrefix(got, before) || !strings.Contains(got, after) {
		t.Errorf("the person's settings changed:\n%s", got)
	}
	if !strings.Contains(got, "check && log <cmd>") {
		t.Errorf("a person's && or <> was rewritten:\n%s", got)
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
		Model string
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	ss := doc.Hooks["SessionStart"]
	if len(ss) != 2 || ss[0].Hooks[0].Command != "echo hello" || ss[1].Matcher != HookMatcher || ss[1].Hooks[0].Command != cmdA || doc.Model != "opus" {
		t.Errorf("SessionStart = %+v", ss)
	}
	if _, err := os.Stat(f.file(".codex/hooks.json")); err != nil {
		t.Errorf("codex hooks.json: %v", err)
	}
	hooks := 0
	for _, e := range Load(f.cfg).Entries {
		if e.IsHook() {
			hooks++
		}
	}
	if hooks != 2 {
		t.Errorf("install list holds %d hooks, want 2", hooks)
	}
	for _, e := range Load(f.cfg).Entries {
		if e.IsHook() && !e.Experimental {
			t.Errorf("a hook is not recorded as experimental: %+v", e)
		}
	}
	if !strings.Contains(out, "experimental: the session-start hook has not been shown to be used") {
		t.Errorf("install did not say the hook is experimental:\n%s", out)
	}

	// A second install adds no second hook.
	if c := Install(f.hookEnv("y\n", cmdA), Options{Experimental: Experiments{Hook: true}}); c != 0 {
		t.Fatal(c)
	}
	if !strings.Contains(f.out.String(), cs+" already runs giraffe map") {
		t.Errorf("second install:\n%s", f.out.String())
	}
	b2, _ := os.ReadFile(cs)
	if string(b2) != got {
		t.Errorf("a second install changed the settings:\n%s", b2)
	}
}

// TestInstall_ReplacesAnotherGiraffesHook: a map hook of another giraffe
// binary is changed in place, not joined by a second.
func TestInstall_ReplacesAnotherGiraffesHook(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	if err := writeHook(cs, "/old/bin/giraffe map"); err != nil {
		t.Fatal(err)
	}
	if c := Install(f.hookEnv("", cmdA), Options{HasAgent: true, Agent: "claude", Experimental: Experiments{Hook: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if !strings.Contains(f.out.String(), "from\n  /old/bin/giraffe map\nto\n  /opt/a/giraffe map") {
		t.Errorf("not shown:\n%s", f.out.String())
	}
	b, _ := os.ReadFile(cs)
	if strings.Count(string(b), "giraffe map") != 1 || !strings.Contains(string(b), cmdA) {
		t.Errorf("settings:\n%s", b)
	}
}

// TestInstall_HookOnlyWhenNamed_AndPathHasNone: without --experimental
// hook nothing is said or asked about a hook and the settings are left
// alone; --path installs a skill only and says so; a file that is not a
// JSON object is reported and not touched.
func TestInstall_HookOnlyWhenNamed_AndPathHasNone(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	if c := Install(f.hookEnv("", cmdA), Options{HasAgent: true, Agent: "claude"}); c != 0 {
		t.Fatal(c)
	}
	if _, err := os.Stat(cs); err == nil || strings.Contains(f.out.String(), "hook") || strings.Contains(f.out.String(), "[y/n]") {
		t.Errorf("a hook was written, shown or asked about:\n%s", f.out.String())
	}
	if c := Install(f.hookEnv("", cmdA), Options{HasPath: true, Path: filepath.Join(f.home, "p"), Experimental: Experiments{Hook: true}}); c != 0 {
		t.Fatal(c)
	}
	if !strings.Contains(f.out.String(), "experimental hook not written: --path installs a skill only") {
		t.Errorf("--path did not say why there is no hook:\n%s", f.out.String())
	}
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte("// a comment\n{}"), 0o644)
	if c := Install(f.hookEnv("", cmdA), Options{HasAgent: true, Agent: "claude", Experimental: Experiments{Hook: true}}); c == 0 {
		t.Errorf("an unreadable settings file was not reported")
	}
	if b, _ := os.ReadFile(cs); string(b) != "// a comment\n{}" {
		t.Errorf("an unreadable settings file was changed: %q", b)
	}
}

// TestUpdate_Hooks: update rewrites a listed hook that runs another
// giraffe, asking once; a hook the person took out is dropped from the
// list and not put back.
func TestUpdate_Hooks(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.hookEnv("y\n", "/old/giraffe map"), Options{Experimental: Experiments{Hook: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	cs, cx := f.file(".claude/settings.json"), f.file(".codex/hooks.json")
	// The person takes Codex's out.
	os.WriteFile(cx, []byte("{}\n"), 0o644)
	if c := Update(f.hookEnv("y\n", cmdA)); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if !strings.Contains(f.out.String(), "and the session-start hook in "+cs+", from\n  /old/giraffe map\nto\n  "+cmdA) {
		t.Errorf("update did not show the change:\n%s", f.out.String())
	}
	if b, _ := os.ReadFile(cs); !strings.Contains(string(b), cmdA) || strings.Contains(string(b), "/old/") {
		t.Errorf("claude settings:\n%s", b)
	}
	if b, _ := os.ReadFile(cx); string(b) != "{}\n" {
		t.Errorf("a hook the person removed was put back:\n%s", b)
	}
	for _, e := range Load(f.cfg).Entries {
		if e.Path == cx {
			t.Errorf("the removed hook is still listed: %+v", e)
		}
	}
}
