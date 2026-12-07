package skillinst

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var dpText = []byte("---\nname: go\ndescription: d\n---\nbody\n")

func (f *fixture) dpEnv(answers string) *Env {
	e := f.env(answers, skillText)
	e.DPGo = dpText
	return e
}

// TestInstall_TheDPPlugin_InPlaceOfTheSkill: with
// --agent claude the dp plugin is asked about first; taken, it is
// installed and enabled from giraffe's marketplace with its manifest
// and /dp:go, and the find-code skill is not written for Claude Code.
func TestInstall_TheDPPlugin_InPlaceOfTheSkill(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte(`{"model": "opus"}`), 0o644)

	if c := Install(f.dpEnv("y\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if !strings.Contains(f.out.String(), "Add the /dp:go plugin?") {
		t.Errorf("install did not ask about the plugin:\n%s", f.out.String())
	}
	if exists(f.file(".claude/skills/find-code/SKILL.md")) {
		t.Error("the find-code skill was written beside the plugin")
	}
	var i struct {
		Plugins map[string][]struct {
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	b, _ := os.ReadFile(f.file(".claude/plugins/installed_plugins.json"))
	json.Unmarshal(b, &i)
	if len(i.Plugins[DPPluginKey]) != 1 {
		t.Fatalf("installed_plugins after install:\n%s", b)
	}
	dir := i.Plugins[DPPluginKey][0].InstallPath
	if have, err := os.ReadFile(filepath.Join(dir, "skills/go/SKILL.md")); err != nil || !bytes.Equal(have, dpText) {
		t.Errorf("skills/go/SKILL.md in the plugin: %q %v", have, err)
	}
	var m struct {
		Name string `json:"name"`
	}
	b, _ = os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if json.Unmarshal(b, &m) != nil || m.Name != "dp" {
		t.Errorf("plugin.json:\n%s", b)
	}
	if exists(filepath.Join(dir, "agents")) {
		t.Error("the plugin carries a subagent")
	}
	var s struct {
		Model          string          `json:"model"`
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	b, _ = os.ReadFile(cs)
	json.Unmarshal(b, &s)
	if s.Model != "opus" || !s.EnabledPlugins[DPPluginKey] || len(s.EnabledPlugins) != 1 {
		t.Errorf("settings after install:\n%s", b)
	}
	if st := f.dpEnv("").dpPluginState(); st != PluginCurrent {
		t.Errorf("state after install = %v", st)
	}
	list := Load(f.cfg)
	if len(list.Entries) != 1 || list.Entries[0].Plugin != DPPluginKey {
		t.Errorf("install list = %+v", list.Entries)
	}
	if n := NotCurrent(f.cfg, skillText); n != 0 {
		t.Errorf("the plugin's entry counts as a stale skill: %d", n)
	}
}

// TestInstall_TheDPPlugin_BesideTheLSPPlugin: both plugins live in
// giraffe's one marketplace, and its marketplace.json lists both.
func TestInstall_TheDPPlugin_BesideTheLSPPlugin(t *testing.T) {
	f := newFixture(t)
	e := f.pluginEnv("y\nn\ny\n") // the dp plugin? y — the hook? n — the LSP plugin? y
	e.DPGo = dpText
	if c := Install(e, Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	var m struct {
		Plugins []struct {
			Name, Source string
		} `json:"plugins"`
	}
	b, _ := os.ReadFile(f.file(".claude/plugins/marketplaces/giraffe/.claude-plugin/marketplace.json"))
	if json.Unmarshal(b, &m) != nil || len(m.Plugins) != 2 {
		t.Fatalf("marketplace.json:\n%s", b)
	}
	if st := pluginState(f.home, "/opt/a/giraffe", langsTS); st != PluginCurrent {
		t.Errorf("the LSP plugin's state = %v", st)
	}
	if st := e.dpPluginState(); st != PluginCurrent {
		t.Errorf("the dp plugin's state = %v", st)
	}
}

// TestInstall_TheDPPlugin_Declined: answering no writes the skill, as
// before.
func TestInstall_TheDPPlugin_Declined(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.dpEnv("n\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if b, _ := os.ReadFile(f.file(".claude/skills/find-code/SKILL.md")); !bytes.Equal(b, skillText) {
		t.Error("the skill was not written")
	}
	if exists(f.file(".claude/plugins")) {
		t.Error("a declined plugin was written")
	}
}

// TestInstall_TheDPPlugin_TakesTheSkillsPlace: the find-code skill
// giraffe wrote earlier goes when the plugin is taken; one the list
// does not have is the person's and stays.
func TestInstall_TheDPPlugin_TakesTheSkillsPlace(t *testing.T) {
	f := newFixture(t)
	Install(f.env("", skillText), Options{Agent: "claude", HasAgent: true})
	skill := f.file(".claude/skills/find-code/SKILL.md")
	if !exists(skill) {
		t.Fatal("setup: no skill")
	}
	if c := Install(f.dpEnv("y\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if exists(skill) {
		t.Errorf("the skill giraffe wrote is still there:\n%s", f.out.String())
	}
	if Load(f.cfg).Has(skill) {
		t.Error("the list still has the skill")
	}

	// A skill the list does not record is left alone.
	g := newFixture(t)
	mine := g.file(".claude/skills/find-code/SKILL.md")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	os.WriteFile(mine, skillText, 0o644)
	if c := Install(g.dpEnv("y\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, g.err.String())
	}
	if !exists(mine) {
		t.Error("a skill the list does not record was removed")
	}
}

// TestUpdate_RewritesTheDPPlugin: a giraffe with another skill rewrites
// the plugin on update.
func TestUpdate_RewritesTheDPPlugin(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.dpEnv("y\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	e := f.dpEnv("y\n")
	e.DPGo = append(append([]byte{}, dpText...), "more\n"...)
	if st := e.dpPluginState(); st != PluginOther {
		t.Fatalf("state for a new skill = %v", st)
	}
	if c := Update(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if st := e.dpPluginState(); st != PluginCurrent {
		t.Errorf("state after update = %v\n%s", st, f.out.String())
	}
}
