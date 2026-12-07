package skillinst

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Uninstall takes out what the install list records
// and nothing else: the skill files giraffe wrote (not one changed by
// hand), its two plugins, its session-start hook and its MCP server. The
// JSON files that held them are the person's and edited the way install
// edits them: giraffe's one key or handler goes, every other key stays.
// Then the entries go from the list. It returns the exit code.
func Uninstall(env *Env) int {
	list := Load(env.CfgDir)
	if len(list.Entries) == 0 {
		env.printf("nothing recorded as installed\n")
		return 0
	}
	code := 0
	// done is what to take from the list: a thing that could not be
	// removed stays in it, so a second run tries again.
	var done []string
	for _, e := range append([]Entry(nil), list.Entries...) {
		var err error
		switch {
		case e.IsPlugin():
			err = env.removePlugin(e)
		case e.IsHook():
			err = env.removeHookEntry(e)
		case e.IsMCP():
			err = env.removeMCPEntry(e)
		default:
			err = env.removeSkill(e)
		}
		if err != nil {
			env.fail("%v", err)
			code = 1
			continue
		}
		done = append(done, e.Path)
	}
	for _, p := range done {
		list.Drop(p)
	}
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		code = 1
	}
	return code
}

// removeSkill removes a skill giraffe wrote, and its directory when that
// is then empty; one changed by hand is the person's and is left.
func (env *Env) removeSkill(e Entry) error {
	if _, err := os.Stat(e.Path); os.IsNotExist(err) {
		return nil // a companion its skill's removal took with it
	}
	if text := env.textFor(e); text == nil || StateOf(e, text) == Hand {
		env.printf("kept %s (changed by hand)\n", e.Path)
		return nil
	}
	if err := os.Remove(e.Path); err != nil && !os.IsNotExist(err) {
		return err
	}
	os.Remove(filepath.Dir(e.Path)) // only when empty
	env.printf("removed %s\n", e.Path)
	for i, p := range env.companionPaths(e.Path) {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if !bytes.Equal(b, env.Companions[i].Text) {
			env.printf("kept %s (changed by hand)\n", p)
			continue
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		os.Remove(filepath.Dir(p))
		env.printf("removed %s\n", p)
	}
	return nil
}

// removePlugin takes the plugin e records out of giraffe's marketplace,
// the cache, installed_plugins.json and settings.json; the marketplace
// itself, and its key in known_marketplaces.json, when no plugin of
// giraffe's is left in it.
func (env *Env) removePlugin(e Entry) error {
	name := strings.TrimSuffix(e.Plugin, "@"+Marketplace)
	market, _ := marketDirs(env.Home, name, "")
	known, installed, settings := pluginJSONFiles(env.Home)
	cacheRoot := filepath.Join(env.Home, ".claude", "plugins", "cache", Marketplace)

	mf := filepath.Join(market, ".claude-plugin", "marketplace.json")
	mkt, err := readObject(mf)
	if err != nil {
		return err
	}
	var listed, plugins []json.RawMessage
	_ = json.Unmarshal(mkt.vals["plugins"], &listed)
	for _, p := range listed {
		var n struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(p, &n) == nil && n.Name != name {
			plugins = append(plugins, p)
		}
	}
	if len(plugins) == 0 {
		if err := os.RemoveAll(market); err != nil {
			return err
		}
		k, err := readObject(known)
		if err != nil {
			return err
		}
		if k.del(Marketplace) {
			if err := writeFile(known, indent(k.marshal())); err != nil {
				return err
			}
		}
	} else if _, err := os.Stat(mf); err == nil {
		if err := os.RemoveAll(filepath.Join(market, name)); err != nil {
			return err
		}
		mkt.set("plugins", joinRaw(plugins))
		if err := writeFile(mf, indent(mkt.marshal())); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(filepath.Join(cacheRoot, name)); err != nil {
		return err
	}
	os.Remove(cacheRoot) // only when empty

	for _, f := range []struct{ file, outer, key string }{
		{installed, "plugins", e.Plugin},
		{settings, "enabledPlugins", e.Plugin},
	} {
		if err := delKey(f.file, f.outer, f.key); err != nil {
			return err
		}
	}
	env.printf("removed the plugin %s (its marketplace entry, its cached copy, its key in %s and %s)\n", e.Plugin, installed, settings)
	return nil
}

// delKey removes key from the object at outer in the JSON file, keeping
// every other key; a file or key that is not there is left as it is.
func delKey(file, outer, key string) error {
	o, err := readObject(file)
	if err != nil {
		return err
	}
	inner, err := parseObject(o.vals[outer])
	if err != nil || !inner.del(key) {
		return nil
	}
	o.set(outer, inner.marshal())
	return writeFile(file, indent(o.marshal()))
}

// removeHookEntry takes giraffe's map handler out of the hook file e
// records: its group goes when it was the group's only handler, and
// every other handler, group and key stays.
func (env *Env) removeHookEntry(e Entry) error {
	o, _, err := readHook(e.Path)
	if err != nil || o == nil {
		return err
	}
	hooks, err := parseObject(o.vals["hooks"])
	if err != nil {
		return nil
	}
	var groups, kept []json.RawMessage
	if json.Unmarshal(hooks.vals[HookEvent], &groups) != nil {
		return nil
	}
	removed := false
	for _, g := range groups {
		go_, err := parseObject(g)
		var hs, keep []json.RawMessage
		if err != nil || json.Unmarshal(go_.vals["hooks"], &hs) != nil {
			kept = append(kept, g)
			continue
		}
		for _, h := range hs {
			ho, err := parseObject(h)
			var c string
			if err == nil && json.Unmarshal(ho.vals["command"], &c) == nil && isMapHook(c) {
				removed = true
				continue
			}
			keep = append(keep, h)
		}
		switch {
		case len(keep) == len(hs):
			kept = append(kept, g)
		case len(keep) > 0:
			go_.set("hooks", joinRaw(keep))
			kept = append(kept, go_.marshal())
		}
	}
	if !removed {
		return nil
	}
	if len(kept) > 0 {
		hooks.set(HookEvent, joinRaw(kept))
	} else {
		hooks.del(HookEvent)
	}
	if len(hooks.keys) > 0 {
		o.set("hooks", hooks.marshal())
	} else {
		o.del("hooks")
	}
	if err := writeFile(e.Path, indent(o.marshal())); err != nil {
		return err
	}
	env.printf("removed giraffe's %s hook from %s\n", HookEvent, e.Path)
	return nil
}

// removeMCPEntry takes giraffe's one key out of "mcpServers" in the
// file e records.
func (env *Env) removeMCPEntry(e Entry) error {
	if err := delKey(e.Path, "mcpServers", MCPServer); err != nil {
		return err
	}
	env.printf("removed the MCP server %s from %s\n", MCPServer, e.Path)
	return nil
}
