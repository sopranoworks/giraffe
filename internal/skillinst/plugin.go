package skillinst

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The language server plugin: `giraffe install` gives
// Claude Code a plugin whose language server is `giraffe lsp`, so the
// LSP tool Claude Code already has answers from giraffe's index. Claude
// Code finds a plugin through a marketplace; giraffe writes a marketplace
// of its own, a directory holding this one plugin, and installs the
// plugin from it the way Claude Code records an install of its own:
//
//	~/.claude/plugins/marketplaces/giraffe/         the marketplace, and the plugin in it
//	~/.claude/plugins/cache/giraffe/giraffe-lsp/<v>/ the installed copy Claude Code loads
//	~/.claude/plugins/known_marketplaces.json        "giraffe": the directory marketplace
//	~/.claude/plugins/installed_plugins.json         "giraffe-lsp@giraffe": the install
//	~/.claude/settings.json                          "enabledPlugins"."giraffe-lsp@giraffe": true
//
// The three JSON files are the person's (and Claude Code's): giraffe sets
// its one key in each and leaves every other byte's meaning alone, as it
// does with a hook. Nothing goes into CLAUDE.md or AGENTS.md. Claude Code
// only: Codex has no LSP tool.

const (
	// Marketplace and PluginName make the plugin's key, PluginKey.
	Marketplace = "giraffe"
	PluginName  = "giraffe-lsp"
	PluginKey   = PluginName + "@" + Marketplace
)

// pluginContent is the plugin's files for the giraffe at command, by
// path in the plugin.
func pluginContent(command string, langs map[string]string) map[string][]byte {
	server := &object{vals: map[string]json.RawMessage{}}
	server.set("command", jsonString(command))
	server.set("args", json.RawMessage(`["lsp"]`))
	exts := make([]string, 0, len(langs))
	for e := range langs {
		exts = append(exts, e)
	}
	sort.Strings(exts)
	m := &object{vals: map[string]json.RawMessage{}}
	for _, e := range exts {
		m.set(e, jsonString(langs[e]))
	}
	server.set("extensionToLanguage", m.marshal())
	// giraffe sends no diagnostics; saying so keeps Claude Code from
	// waiting for any after an edit.
	server.set("diagnostics", json.RawMessage("false"))
	lsp := &object{vals: map[string]json.RawMessage{}}
	lsp.set("giraffe", server.marshal())

	manifest := &object{vals: map[string]json.RawMessage{}}
	manifest.set("name", jsonString(PluginName))
	manifest.set("version", jsonString(pluginVersion(command, langs)))
	manifest.set("description", jsonString("giraffe's index behind Claude Code's LSP tool: definitions, references, implementations, call hierarchy, symbols"))
	return map[string][]byte{
		".claude-plugin/plugin.json": indent(manifest.marshal()),
		".lsp.json":                  indent(lsp.marshal()),
	}
}

// pluginVersion names the plugin's content: the command and languages it
// was written for.
func pluginVersion(command string, langs map[string]string) string {
	b, _ := json.Marshal(map[string]any{"command": command, "languages": langs})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:6])
}

// pluginDirs are where the language server plugin's two copies go under
// home.
func pluginDirs(home, command string, langs map[string]string) (market, cache string) {
	return marketDirs(home, PluginName, pluginVersion(command, langs))
}

// marketDirs are giraffe's marketplace under home and where the plugin
// name at version is installed from it.
func marketDirs(home, name, version string) (market, cache string) {
	root := filepath.Join(home, ".claude", "plugins")
	return filepath.Join(root, "marketplaces", Marketplace),
		filepath.Join(root, "cache", Marketplace, name, version)
}

func pluginJSONFiles(home string) (known, installed, settings string) {
	root := filepath.Join(home, ".claude", "plugins")
	return filepath.Join(root, "known_marketplaces.json"), filepath.Join(root, "installed_plugins.json"),
		filepath.Join(home, ".claude", "settings.json")
}

// PluginState is how Claude Code's records stand against the plugin
// this giraffe would write.
type PluginState int

const (
	// PluginAbsent: not installed, or not enabled.
	PluginAbsent PluginState = iota
	// PluginOther: installed and enabled, but not this giraffe's.
	PluginOther
	// PluginCurrent: installed, enabled, and what this giraffe writes.
	PluginCurrent
)

func readObject(file string) (*object, error) {
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return &object{vals: map[string]json.RawMessage{}}, nil
	}
	if err != nil {
		return nil, err
	}
	o, err := parseObject(b)
	if err != nil {
		return nil, fmt.Errorf("%s is not a JSON object; nothing written", file)
	}
	return o, nil
}

func pluginState(home, command string, langs map[string]string) PluginState {
	return marketPluginState(home, PluginName, pluginVersion(command, langs), pluginContent(command, langs))
}

// marketPluginState is how the plugin name from giraffe's marketplace
// stands against content at version.
func marketPluginState(home, name, version string, content map[string][]byte) PluginState {
	key := name + "@" + Marketplace
	_, installed, settings := pluginJSONFiles(home)
	s, err := readObject(settings)
	if err != nil {
		return PluginAbsent
	}
	enabled, err := parseObject(s.vals["enabledPlugins"])
	if err != nil || string(enabled.vals[key]) != "true" {
		return PluginAbsent
	}
	i, err := readObject(installed)
	if err != nil {
		return PluginAbsent
	}
	plugins, err := parseObject(i.vals["plugins"])
	if err != nil {
		return PluginAbsent
	}
	var recs []struct {
		InstallPath string `json:"installPath"`
	}
	if json.Unmarshal(plugins.vals[key], &recs) != nil || len(recs) == 0 {
		return PluginAbsent
	}
	_, cache := marketDirs(home, name, version)
	if recs[0].InstallPath != cache {
		return PluginOther
	}
	for p, want := range content {
		if have, err := os.ReadFile(filepath.Join(cache, p)); err != nil || !bytes.Equal(have, want) {
			return PluginOther
		}
	}
	return PluginCurrent
}

// writePlugin writes the language server plugin, installs it and enables
// it.
func writePlugin(home, command string, langs map[string]string) error {
	return installMarketPlugin(home, PluginName, pluginVersion(command, langs),
		"giraffe's index behind Claude Code's LSP tool", pluginContent(command, langs))
}

// installMarketPlugin writes the plugin name's content at version into
// giraffe's marketplace, lists it there beside the marketplace's other
// plugins, and installs and enables it the way Claude Code records an
// install of its own.
func installMarketPlugin(home, name, version, description string, content map[string][]byte) error {
	key := name + "@" + Marketplace
	market, cache := marketDirs(home, name, version)
	for _, dir := range []string{filepath.Join(market, name), cache} {
		for p, b := range content {
			f := filepath.Join(dir, p)
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				return err
			}
			if err := writeFile(f, b); err != nil {
				return err
			}
		}
	}
	entry := &object{vals: map[string]json.RawMessage{}}
	entry.set("name", jsonString(name))
	entry.set("source", jsonString("./"+name))
	entry.set("description", jsonString(description))
	mf := filepath.Join(market, ".claude-plugin", "marketplace.json")
	mkt, err := readObject(mf)
	if err != nil {
		return err
	}
	mkt.set("name", jsonString(Marketplace))
	mkt.set("owner", json.RawMessage(`{"name":"giraffe"}`))
	var listed []json.RawMessage
	_ = json.Unmarshal(mkt.vals["plugins"], &listed)
	var plugins []json.RawMessage
	for _, p := range listed {
		var n struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(p, &n) == nil && n.Name != name {
			plugins = append(plugins, p)
		}
	}
	mkt.set("plugins", joinRaw(append(plugins, entry.marshal())))
	if err := os.MkdirAll(filepath.Dir(mf), 0o755); err != nil {
		return err
	}
	if err := writeFile(mf, indent(mkt.marshal())); err != nil {
		return err
	}

	now := jsonString(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	known, installed, settings := pluginJSONFiles(home)
	k, err := readObject(known)
	if err != nil {
		return err
	}
	src := &object{vals: map[string]json.RawMessage{}}
	src.set("source", jsonString("directory"))
	src.set("path", jsonString(market))
	km := &object{vals: map[string]json.RawMessage{}}
	km.set("source", src.marshal())
	km.set("installLocation", jsonString(market))
	km.set("lastUpdated", now)
	k.set(Marketplace, km.marshal())

	i, err := readObject(installed)
	if err != nil {
		return err
	}
	if _, ok := i.vals["version"]; !ok {
		i.set("version", json.RawMessage("2"))
	}
	ps, err := parseObject(i.vals["plugins"])
	if err != nil {
		return fmt.Errorf("%s: \"plugins\" is not an object; nothing written", installed)
	}
	rec := &object{vals: map[string]json.RawMessage{}}
	rec.set("scope", jsonString("user"))
	rec.set("installPath", jsonString(cache))
	rec.set("version", jsonString(version))
	rec.set("installedAt", now)
	rec.set("lastUpdated", now)
	ps.set(key, joinRaw([]json.RawMessage{rec.marshal()}))
	i.set("plugins", ps.marshal())

	s, err := readObject(settings)
	if err != nil {
		return err
	}
	enabled, err := parseObject(s.vals["enabledPlugins"])
	if err != nil {
		return fmt.Errorf("%s: \"enabledPlugins\" is not an object; nothing written", settings)
	}
	enabled.set(key, json.RawMessage("true"))
	s.set("enabledPlugins", enabled.marshal())

	for f, o := range map[string]*object{known: k, installed: i, settings: s} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		if err := writeFile(f, indent(o.marshal())); err != nil {
			return err
		}
	}
	return nil
}

// pluginOffered reports whether this install would offer the plugin: for
// Claude Code, at the person's own (global) scope, with a command to run.
func (env *Env) pluginOffered(o Options, agents []Agent) bool {
	if env.LSPCommand == "" || o.HasPath || o.Local {
		return false
	}
	if o.HasAgent {
		return o.Agent == "claude"
	}
	_, ok := Find(agents, "claude")
	return ok
}

// showPlugin prints what writing the plugin would do and reports whether
// there is anything to write.
func (env *Env) showPlugin() bool {
	switch pluginState(env.Home, env.LSPCommand, env.LSPLanguages) {
	case PluginCurrent:
		env.printf("Claude Code already has giraffe's language server plugin (%s)\n", PluginKey)
		return false
	case PluginOther:
		env.printf("giraffe will rewrite its language server plugin for Claude Code (%s) to run\n  %s lsp\n", PluginKey, env.LSPCommand)
	default:
		market, cache := pluginDirs(env.Home, env.LSPCommand, env.LSPLanguages)
		known, installed, settings := pluginJSONFiles(env.Home)
		env.printf("giraffe will add a language server plugin for Claude Code (%s): its LSP tool then asks\n  %s lsp\n", PluginKey, env.LSPCommand)
		env.printf("writing\n  %s\n  %s\nand setting its one key in\n  %s\n  %s\n  %s (\"enabledPlugins\")\n  (nothing else in those files changes)\n",
			market, cache, known, installed, settings)
	}
	return true
}

// writePluginAndRecord writes the plugin and records it in the list.
func (env *Env) writePluginAndRecord() int {
	if err := writePlugin(env.Home, env.LSPCommand, env.LSPLanguages); err != nil {
		env.fail("the language server plugin was not written: %v", err)
		return 1
	}
	_, cache := pluginDirs(env.Home, env.LSPCommand, env.LSPLanguages)
	list := Load(env.CfgDir)
	list.SetPlugin(filepath.Join(cache, ".lsp.json"), PluginKey, env.LSPCommand)
	env.printf("wrote and enabled the language server plugin %s\n", PluginKey)
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		return 1
	}
	return 0
}
