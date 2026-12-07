package skillinst

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// The dp plugin: for Claude Code at the person's own
// scope, `giraffe install` puts the /dp:go skill into a plugin of its
// own in giraffe's marketplace, beside the language server plugin, and
// does not write the find-code skill on its own beside it:
//
//	~/.claude/plugins/marketplaces/giraffe/dp/       the plugin in the marketplace
//	~/.claude/plugins/cache/giraffe/dp/<v>/          the installed copy Claude Code loads
//	  .claude-plugin/plugin.json
//	  skills/go/SKILL.md                             the skill, as /dp:go
//
// and its key, dp@giraffe, in the same three JSON files as the language
// server plugin's.

const (
	// DPPluginName and Marketplace make the plugin's key, DPPluginKey.
	DPPluginName = "dp"
	DPPluginKey  = DPPluginName + "@" + Marketplace
	// dpSkill is the skill's directory in the plugin, and so the name
	// after the colon in /dp:go.
	dpSkill = "go"
)

// dpPluginContent is the plugin's files, by path in the plugin.
func dpPluginContent(skill []byte) map[string][]byte {
	manifest := &object{vals: map[string]json.RawMessage{}}
	manifest.set("name", jsonString(DPPluginName))
	manifest.set("version", jsonString(dpPluginVersion(skill)))
	manifest.set("description", jsonString("/dp:go: implement a task by following and reusing the repository's existing code, with giraffe find at each step"))
	return map[string][]byte{
		".claude-plugin/plugin.json":     indent(manifest.marshal()),
		"skills/" + dpSkill + "/" + File: skill,
	}
}

// dpPluginVersion names the plugin's content: the skill it carries.
func dpPluginVersion(skill []byte) string {
	s := sha256.Sum256(skill)
	return hex.EncodeToString(s[:6])
}

func (env *Env) dpPluginState() PluginState {
	return marketPluginState(env.Home, DPPluginName, dpPluginVersion(env.DPGo), dpPluginContent(env.DPGo))
}

// dpPluginOffered reports whether this install would offer the plugin:
// for Claude Code, at the person's own (global) scope, with a skill to
// carry.
func (env *Env) dpPluginOffered(o Options, agents []Agent) bool {
	if len(env.DPGo) == 0 || o.HasPath || o.Local {
		return false
	}
	if o.HasAgent {
		return o.Agent == "claude"
	}
	_, ok := Find(agents, "claude")
	return ok
}

// claudeSkill is the find-code SKILL.md the plugin keeps from being
// written: Claude Code's global skill, "" when there is no claude agent.
func (env *Env) claudeSkill(agents []Agent) string {
	a, ok := Find(agents, "claude")
	if !ok {
		return ""
	}
	d, err := a.Dir(Global, env.Home, "")
	if err != nil {
		return ""
	}
	return filepath.Join(d, File)
}

// showDPPlugin prints what writing the plugin would do and reports
// whether there is anything to write.
func (env *Env) showDPPlugin() bool {
	version := dpPluginVersion(env.DPGo)
	switch env.dpPluginState() {
	case PluginCurrent:
		env.printf("Claude Code already has giraffe's dp plugin (%s)\n", DPPluginKey)
		return false
	case PluginOther:
		env.printf("giraffe will rewrite its dp plugin for Claude Code (%s): /%s:%s\n", DPPluginKey, DPPluginName, dpSkill)
	default:
		market, cache := marketDirs(env.Home, DPPluginName, version)
		known, installed, settings := pluginJSONFiles(env.Home)
		env.printf("giraffe will add a plugin for Claude Code (%s): /%s:%s implements a task by reusing the repository's existing code, with giraffe find at each step; the find-code skill is not written beside it\n",
			DPPluginKey, DPPluginName, dpSkill)
		env.printf("writing\n  %s\n  %s\nand setting its one key in\n  %s\n  %s\n  %s (\"enabledPlugins\")\n  (nothing else in those files changes)\n",
			filepath.Join(market, DPPluginName), cache, known, installed, settings)
	}
	return true
}

// writeDPPluginAndRecord writes the plugin and records it in the list.
// The find-code skill giraffe wrote at skill earlier, when the list has
// it, goes: the plugin is what the person has instead.
func (env *Env) writeDPPluginAndRecord(skill string) int {
	version := dpPluginVersion(env.DPGo)
	if err := installMarketPlugin(env.Home, DPPluginName, version,
		"/dp:go: implement a task by reusing the repository's existing code", dpPluginContent(env.DPGo)); err != nil {
		env.fail("the plugin was not written: %v", err)
		return 1
	}
	_, cache := marketDirs(env.Home, DPPluginName, version)
	list := Load(env.CfgDir)
	list.SetPlugin(filepath.Join(cache, ".claude-plugin", "plugin.json"), DPPluginKey, "")
	env.printf("wrote and enabled the plugin %s (/%s:%s)\n", DPPluginKey, DPPluginName, dpSkill)
	if skill != "" && list.Has(skill) {
		if b, err := os.ReadFile(skill); err == nil && isGiraffeSkill(b) {
			if err := os.Remove(skill); err == nil {
				os.Remove(filepath.Dir(skill)) // only when empty
				env.printf("removed %s (the plugin is what Claude Code has now)\n", skill)
			}
		}
		list.Drop(skill)
	}
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		return 1
	}
	return 0
}

// without is files with drop left out.
func without(files []string, drop string) []string {
	var out []string
	for _, f := range files {
		if f != drop {
			out = append(out, f)
		}
	}
	return out
}
