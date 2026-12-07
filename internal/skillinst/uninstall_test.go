package skillinst

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUninstall: after an install that took every experiment — the dp
// plugin, the hook, the MCP server — and a language server plugin an
// earlier giraffe wrote, uninstall leaves no dp or language server record, keeps every other key of the person's files,
// and empties the list.
func TestUninstall(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte(`{"model": "opus", "enabledPlugins": {"other@market": true}}`), 0o644)
	cj := f.file(".claude.json")
	os.WriteFile(cj, []byte(`{"theme": "dark", "mcpServers": {"mine": {"command": "x"}}}`), 0o644)
	e := f.pluginEnv("")
	e.DPGo = dpText
	e.MCPCommand = "/opt/a/giraffe"
	if c := Install(e, Options{Agent: "claude", HasAgent: true, Experimental: Experiments{Hook: true, MCP: true, DP: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if c := e.writePluginAndRecord(); c != 0 { // as an earlier giraffe did
		t.Fatal(c, f.err.String())
	}
	if len(Load(f.cfg).Entries) != 4 {
		t.Fatalf("setup: install list = %+v", Load(f.cfg).Entries)
	}
	skill := f.file(".claude/skills/find-code/SKILL.md")
	os.MkdirAll(filepath.Dir(skill), 0o755)
	os.WriteFile(skill, skillText, 0o644)
	list := Load(f.cfg)
	list.Set(skill, skillText)
	list.Save()

	if c := Uninstall(f.dpEnv("")); c != 0 {
		t.Fatal(c, f.err.String())
	}
	for _, p := range []string{".claude/plugins/marketplaces/giraffe", ".claude/plugins/cache/giraffe", ".claude/skills/find-code"} {
		if exists(f.file(p)) {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range []string{".claude/settings.json", ".claude/plugins/installed_plugins.json", ".claude/plugins/known_marketplaces.json", ".claude.json"} {
		if b, _ := os.ReadFile(f.file(p)); strings.Contains(string(b), "giraffe") || strings.Contains(string(b), "dp@") {
			t.Errorf("%s still names giraffe:\n%s", p, b)
		}
	}
	var s struct {
		Model          string          `json:"model"`
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	b, _ := os.ReadFile(cs)
	json.Unmarshal(b, &s)
	if s.Model != "opus" || !s.EnabledPlugins["other@market"] || len(s.EnabledPlugins) != 1 {
		t.Errorf("settings after uninstall:\n%s", b)
	}
	var c struct {
		Theme   string                     `json:"theme"`
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	b, _ = os.ReadFile(cj)
	json.Unmarshal(b, &c)
	if c.Theme != "dark" || len(c.Servers) != 1 || c.Servers["mine"] == nil {
		t.Errorf(".claude.json after uninstall:\n%s", b)
	}
	if n := len(Load(f.cfg).Entries); n != 0 {
		t.Errorf("install list has %d entries", n)
	}
}

// TestUninstall_LeavesASkillChangedByHand: a skill the person edited
// stays, and is said to.
func TestUninstall_LeavesASkillChangedByHand(t *testing.T) {
	f := newFixture(t)
	Install(f.env("", skillText), Options{Agent: "claude", HasAgent: true})
	skill := f.file(".claude/skills/find-code/SKILL.md")
	os.WriteFile(skill, []byte("mine"), 0o644)
	if c := Uninstall(f.env("", skillText)); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if b, _ := os.ReadFile(skill); string(b) != "mine" {
		t.Errorf("the skill changed by hand: %q", b)
	}
	if !strings.Contains(f.out.String(), "kept "+skill) {
		t.Errorf("uninstall did not say it kept the skill:\n%s", f.out.String())
	}
}
