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

// TestInstall_TheDPPlugin_InPlaceOfTheSkill: with --agent claude
// --experimental dp the plugin is written without a question, installed
// and enabled from giraffe's marketplace with its manifest and /dp:go,
// said to be experimental, and the find-code skill is not written for
// Claude Code.
func TestInstall_TheDPPlugin_InPlaceOfTheSkill(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte(`{"model": "opus"}`), 0o644)

	if c := Install(f.dpEnv(""), Options{Agent: "claude", HasAgent: true, Experimental: Experiments{DP: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if strings.Contains(f.out.String(), "[y/n]") || !strings.Contains(f.out.String(), "experimental: the /dp:go plugin") {
		t.Errorf("install asked, or did not say the plugin is experimental:\n%s", f.out.String())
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
	if len(list.Entries) < 1 || list.Entries[0].Plugin != DPPluginKey || !list.Entries[0].Experimental {
		t.Errorf("install list = %+v", list.Entries)
	}
	if n := NotCurrent(f.cfg, skillText); n != 0 {
		t.Errorf("the plugin's entry counts as a stale skill: %d", n)
	}
}

// TestInstall_TheDPPlugin_NotWithoutTheFlag: without --experimental dp
// nothing is asked and the skill is written, as for any agent.
func TestInstall_TheDPPlugin_NotWithoutTheFlag(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.dpEnv(""), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if b, _ := os.ReadFile(f.file(".claude/skills/find-code/SKILL.md")); !bytes.Equal(b, skillText) {
		t.Error("the skill was not written")
	}
	if exists(f.file(".claude/plugins")) || strings.Contains(f.out.String(), "[y/n]") {
		t.Errorf("the plugin was written or asked about:\n%s", f.out.String())
	}
}

// TestInstall_TheDPPlugin_ElsewhereNotWritten: --experimental dp for
// another agent, or at local scope, writes no plugin and says why.
func TestInstall_TheDPPlugin_ElsewhereNotWritten(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.dpEnv(""), Options{Agent: "codex", HasAgent: true, Experimental: Experiments{DP: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if exists(f.file(".claude/plugins")) || !strings.Contains(f.out.String(), "experimental dp not written") {
		t.Errorf("a plugin was written for codex, or nothing said:\n%s", f.out.String())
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
	if c := Install(f.dpEnv(""), Options{Agent: "claude", HasAgent: true, Experimental: Experiments{DP: true}}); c != 0 {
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
	if c := Install(g.dpEnv(""), Options{Agent: "claude", HasAgent: true, Experimental: Experiments{DP: true}}); c != 0 {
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
	if c := Install(f.dpEnv(""), Options{Agent: "claude", HasAgent: true, Experimental: Experiments{DP: true}}); c != 0 {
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
