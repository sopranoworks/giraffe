package skillinst

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var langsTS = map[string]string{".go": "go", ".ts": "typescript", ".tsx": "typescriptreact"}

func (f *fixture) pluginEnv(answers string) *Env {
	e := f.hookEnv(answers, cmdA)
	e.LSPCommand = "/opt/a/giraffe"
	e.LSPLanguages = langsTS
	return e
}

// TestInstall_ThePlugin_AskedOnItsOwn: with --agent
// claude the language server plugin is shown and asked about apart from
// the skill and the hook; answering no to those and yes to it writes the
// plugin alone, installed and enabled the way Claude Code records an
// install, and keeps the person's settings and other plugins.
func TestInstall_ThePlugin_AskedOnItsOwn(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte(`{"model": "opus", "enabledPlugins": {"other@market": true}}`), 0o644)
	ip := f.file(".claude/plugins/installed_plugins.json")
	os.MkdirAll(filepath.Dir(ip), 0o755)
	os.WriteFile(ip, []byte(`{"version": 2, "plugins": {"other@market": [{"scope": "user", "installPath": "/x"}]}}`), 0o644)
	skill := f.file(".claude/skills/find-code/SKILL.md")
	os.MkdirAll(filepath.Dir(skill), 0o755)
	os.WriteFile(skill, []byte("mine"), 0o644)

	// overwrite the skill? n — add the hook? n — add the plugin? y
	if c := Install(f.pluginEnv("n\nn\ny\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if b, _ := os.ReadFile(skill); string(b) != "mine" {
		t.Errorf("the skill was overwritten: %q", b)
	}
	if !strings.Contains(f.out.String(), "Add the language server plugin?") || !strings.Contains(f.out.String(), "hook not written") {
		t.Errorf("install did not ask about the plugin on its own:\n%s", f.out.String())
	}
	var s struct {
		Model          string          `json:"model"`
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
		Hooks          json.RawMessage `json:"hooks"`
	}
	b, _ := os.ReadFile(cs)
	json.Unmarshal(b, &s)
	if s.Model != "opus" || !s.EnabledPlugins["other@market"] || !s.EnabledPlugins[PluginKey] || s.Hooks != nil {
		t.Errorf("settings after install:\n%s", b)
	}
	var i struct {
		Plugins map[string][]struct {
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	b, _ = os.ReadFile(ip)
	json.Unmarshal(b, &i)
	if len(i.Plugins["other@market"]) != 1 || len(i.Plugins[PluginKey]) != 1 {
		t.Fatalf("installed_plugins after install:\n%s", b)
	}
	lsp, err := os.ReadFile(filepath.Join(i.Plugins[PluginKey][0].InstallPath, ".lsp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]struct {
		Command             string            `json:"command"`
		Args                []string          `json:"args"`
		ExtensionToLanguage map[string]string `json:"extensionToLanguage"`
		Diagnostics         bool              `json:"diagnostics"`
	}
	if json.Unmarshal(lsp, &cfg) != nil || cfg["giraffe"].Command != "/opt/a/giraffe" || strings.Join(cfg["giraffe"].Args, " ") != "lsp" ||
		cfg["giraffe"].ExtensionToLanguage[".tsx"] != "typescriptreact" || cfg["giraffe"].Diagnostics {
		t.Errorf(".lsp.json:\n%s", lsp)
	}
	var k map[string]struct {
		Source struct {
			Source, Path string
		} `json:"source"`
	}
	b, _ = os.ReadFile(f.file(".claude/plugins/known_marketplaces.json"))
	if json.Unmarshal(b, &k) != nil || k[Marketplace].Source.Source != "directory" ||
		!exists(filepath.Join(k[Marketplace].Source.Path, ".claude-plugin", "marketplace.json")) {
		t.Errorf("known_marketplaces after install:\n%s", b)
	}
	if st := pluginState(f.home, "/opt/a/giraffe", langsTS); st != PluginCurrent {
		t.Errorf("state after install = %v", st)
	}
	list := Load(f.cfg)
	if len(list.Entries) != 1 || !list.Entries[0].IsPlugin() {
		t.Errorf("install list = %+v", list.Entries)
	}
	if n := NotCurrent(f.cfg, skillText); n != 0 {
		t.Errorf("the plugin's entry counts as a stale skill: %d", n)
	}
}

// TestUpdate_RewritesThePluginForANewCommand: a giraffe at another path
// rewrites the plugin on update; one the person disabled is left out.
func TestUpdate_RewritesThePluginForANewCommand(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.pluginEnv("n\ny\n"), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	e := f.pluginEnv("y\n")
	e.LSPCommand = "/opt/b/giraffe"
	if st := pluginState(f.home, e.LSPCommand, langsTS); st != PluginOther {
		t.Fatalf("state for a new command = %v", st)
	}
	if c := Update(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if st := pluginState(f.home, e.LSPCommand, langsTS); st != PluginCurrent {
		t.Errorf("state after update = %v\n%s", st, f.out.String())
	}

	cs := f.file(".claude/settings.json")
	b, _ := os.ReadFile(cs)
	os.WriteFile(cs, []byte(strings.Replace(string(b), `"`+PluginKey+`": true`, `"`+PluginKey+`": false`, 1)), 0o644)
	e = f.pluginEnv("y\n")
	e.LSPCommand = "/opt/c/giraffe"
	Update(e)
	if strings.Contains(f.out.String(), "language server plugin") {
		t.Errorf("update rewrote a plugin the person disabled:\n%s", f.out.String())
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
