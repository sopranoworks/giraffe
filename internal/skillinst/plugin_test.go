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

// TestInstall_ThePlugin_NotOffered: the language server plugin is
// neither written nor asked about, whatever install is given.
func TestInstall_ThePlugin_NotOffered(t *testing.T) {
	for _, o := range []Options{
		{Agent: "claude", HasAgent: true},
		{Agent: "claude", HasAgent: true, Experimental: Experiments{Hook: true, MCP: true, DP: true}},
		{},
	} {
		f := newFixture(t)
		e := f.pluginEnv("y\n") // Install? y, for every agent
		e.MCPCommand = "/opt/a/giraffe"
		e.DPGo = dpText
		if c := Install(e, o); c != 0 {
			t.Fatal(c, f.err.String())
		}
		if pluginState(f.home, "/opt/a/giraffe", langsTS) != PluginAbsent || strings.Contains(f.out.String(), "language server") {
			t.Errorf("%+v: the language server plugin was written or spoken of:\n%s", o, f.out.String())
		}
		for _, e := range Load(f.cfg).Entries {
			if e.Plugin == PluginKey {
				t.Errorf("%+v: the list has the language server plugin", o)
			}
		}
	}
}

// TestUpdate_LeavesAnEarlierPlugin_UninstallRemovesIt: a language
// server plugin an earlier giraffe wrote and recorded is not rewritten by
// update, which says so, and uninstall takes it out, keeping the
// person's other plugins and settings.
func TestUpdate_LeavesAnEarlierPlugin_UninstallRemovesIt(t *testing.T) {
	f := newFixture(t)
	cs := f.file(".claude/settings.json")
	os.MkdirAll(filepath.Dir(cs), 0o755)
	os.WriteFile(cs, []byte(`{"model": "opus", "enabledPlugins": {"other@market": true}}`), 0o644)
	if c := f.pluginEnv("").writePluginAndRecord(); c != 0 {
		t.Fatal(c, f.err.String())
	}
	e := f.pluginEnv("y\n")
	e.LSPCommand = "/opt/b/giraffe"
	if c := Update(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if st := pluginState(f.home, "/opt/a/giraffe", langsTS); st != PluginCurrent {
		t.Errorf("update changed the earlier plugin: state %v\n%s", st, f.out.String())
	}
	if !strings.Contains(f.out.String(), "is not offered any more and is left as it is") {
		t.Errorf("update did not say the plugin is left:\n%s", f.out.String())
	}
	if c := Uninstall(f.pluginEnv("")); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if st := pluginState(f.home, "/opt/a/giraffe", langsTS); st != PluginAbsent {
		t.Errorf("uninstall left the plugin: state %v", st)
	}
	var s struct {
		Model          string          `json:"model"`
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	b, _ := os.ReadFile(cs)
	json.Unmarshal(b, &s)
	if s.Model != "opus" || !s.EnabledPlugins["other@market"] || s.EnabledPlugins[PluginKey] {
		t.Errorf("settings after uninstall:\n%s", b)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
