package skillinst

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The session-start hook: `giraffe install` adds one
// command to an agent's own hook configuration, so that `giraffe map`
// runs when a session starts, is resumed or cleared, and after the
// conversation is compacted — the map reaches the agent's context
// without the agent asking for it. Two agents have such a hook:
//
//   - Claude Code reads SessionStart hooks from its settings,
//     ~/.claude/settings.json and <repository>/.claude/settings.json,
//     and adds a hook's plain standard output to the context; the
//     source matched is startup, resume, clear or compact.
//   - Codex reads them from ~/.codex/hooks.json and
//     <repository>/.codex/hooks.json in the same shape, with the same
//     four sources, and adds plain standard output as developer
//     context. Codex runs a hook only once the person has reviewed and
//     trusted it (/hooks in the CLI), so install says so.
//     (https://developers.openai.com/codex/hooks, read 2026-10-14.)
//
// Both files are the person's: giraffe adds its one entry and changes
// nothing else in them — every other key, hook and value stays as it
// was, in its order. A file that is not a JSON object is not touched.

// HookEvent and HookMatcher are where the map's hook sits in both
// agents' configuration.
const (
	HookEvent   = "SessionStart"
	HookMatcher = "startup|resume|clear|compact"
	// hookTimeout is the agent's own ceiling on the hook, in seconds,
	// above the map's own bound (5 s): a hook that somehow hangs is
	// ended by the agent, not waited for.
	hookTimeout = 10
)

// HookCommand is the command a hook runs for the giraffe at exe: the
// absolute path, so the hook does not depend on the agent's PATH.
func HookCommand(exe string) string {
	if strings.ContainsAny(exe, " \t'\"\\$`") {
		exe = "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	}
	return exe + " map"
}

// isMapHook reports whether a hook command is a giraffe map hook, by
// any giraffe binary: what a second install finds instead of adding a
// second one.
func isMapHook(cmd string) bool {
	f := strings.Fields(cmd)
	if len(f) != 2 || f[1] != "map" {
		return false
	}
	return filepath.Base(strings.Trim(f[0], `'"`)) == "giraffe"
}

// hookFile is the agent's hook configuration file at scope, "" for an
// agent with no session-start hook giraffe knows.
func (a Agent) hookFile(s Scope, home, repo string) (string, error) {
	rel := a.HookGlobal
	if s == Local {
		rel = a.HookLocal
	}
	if rel == "" {
		return "", nil
	}
	return Agent{Global: a.HookGlobal, Local: a.HookLocal}.dirOf(rel, s, home, repo)
}

// dirOf resolves an agent path the way Dir does.
func (a Agent) dirOf(p string, s Scope, home, repo string) (string, error) {
	if s == Local {
		return Agent{Local: p}.Dir(Local, home, repo)
	}
	return Agent{Global: p}.Dir(Global, home, repo)
}

// object is a JSON object with its keys in the order they were written,
// each value kept as its own bytes: what lets giraffe add one entry to
// a person's file and leave the rest exactly as it was.
type object struct {
	keys []string
	vals map[string]json.RawMessage
}

func parseObject(b []byte) (*object, error) {
	o := &object{vals: map[string]json.RawMessage{}}
	if len(bytes.TrimSpace(b)) == 0 {
		return o, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not a JSON object")
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := t.(string)
		if !ok {
			return nil, fmt.Errorf("not a JSON object")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if _, dup := o.vals[k]; !dup {
			o.keys = append(o.keys, k)
		}
		o.vals[k] = v
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("more than one JSON value")
	}
	return o, nil
}

func (o *object) set(k string, v json.RawMessage) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

// del removes k, and reports whether it was there.
func (o *object) del(k string) bool {
	if _, ok := o.vals[k]; !ok {
		return false
	}
	delete(o.vals, k)
	for i, x := range o.keys {
		if x == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
	return true
}

func (o *object) marshal() []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jsonString(k))
		b.WriteByte(':')
		b.Write(o.vals[k])
	}
	b.WriteByte('}')
	return b.Bytes()
}

// indent is how both agents write their files: two spaces.
func indent(b []byte) []byte {
	var out bytes.Buffer
	if json.Indent(&out, b, "", "  ") != nil {
		return b
	}
	out.WriteByte('\n')
	return out.Bytes()
}

// hookGroup is the entry giraffe adds under SessionStart, its keys in
// the order the agents' documentation writes them.
func hookGroup(command string) json.RawMessage {
	h := &object{vals: map[string]json.RawMessage{}}
	h.set("type", jsonString("command"))
	h.set("command", jsonString(command))
	h.set("timeout", json.RawMessage(fmt.Sprint(hookTimeout)))
	g := &object{vals: map[string]json.RawMessage{}}
	g.set("matcher", jsonString(HookMatcher))
	g.set("hooks", joinRaw([]json.RawMessage{h.marshal()}))
	return g.marshal()
}

// jsonString encodes s without escaping <, > and & — encoding/json's
// default for HTML, which would rewrite a person's && in a hook command
// they wrote, though it means the same.
func jsonString(s string) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(b.Bytes(), "\n")
}

// joinRaw is a JSON list of values kept as their own bytes.
func joinRaw(vs []json.RawMessage) json.RawMessage {
	b := []byte{'['}
	for i, v := range vs {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, v...)
	}
	return append(b, ']')
}

// HookState is how a hook file stands against the command this giraffe
// would write.
type HookState int

const (
	HookAbsent  HookState = iota // no giraffe map hook in the file (or no file)
	HookCurrent                  // the hook runs this giraffe
	HookOther                    // a giraffe map hook that runs another giraffe binary
)

// readHook returns the file's parsed object (nil when the file does not
// exist), the command of the giraffe map hook in it ("" when none), and
// an error when the file exists but is not a JSON object giraffe can
// edit.
func readHook(file string) (*object, string, error) {
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	o, err := parseObject(b)
	if err != nil {
		return nil, "", fmt.Errorf("%s is not a JSON object giraffe can edit (%v); nothing written", file, err)
	}
	return o, findMapHook(o), nil
}

// findMapHook is the command of the giraffe map hook under
// hooks.SessionStart, "" when there is none.
func findMapHook(o *object) string {
	for _, h := range sessionHandlers(o) {
		if h.Type == "command" && isMapHook(h.Command) {
			return h.Command
		}
	}
	return ""
}

type handler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

func sessionHandlers(o *object) []handler {
	hooks, err := parseObject(o.vals["hooks"])
	if err != nil {
		return nil
	}
	var groups []struct {
		Hooks []handler `json:"hooks"`
	}
	if json.Unmarshal(hooks.vals[HookEvent], &groups) != nil {
		return nil
	}
	var out []handler
	for _, g := range groups {
		out = append(out, g.Hooks...)
	}
	return out
}

// stateOf is the hook state of file for command.
func stateOf(file, command string) (HookState, string, error) {
	_, have, err := readHook(file)
	switch {
	case err != nil:
		return HookAbsent, "", err
	case have == "":
		return HookAbsent, "", nil
	case have == command:
		return HookCurrent, have, nil
	}
	return HookOther, have, nil
}

// writeHook puts command's hook into file: a giraffe map hook already
// there gets its command replaced, in place; otherwise one group is
// appended to hooks.SessionStart, creating what is missing. Everything
// else in the file is kept, in its order.
func writeHook(file, command string) error {
	o, _, err := readHook(file)
	if err != nil {
		return err
	}
	if o == nil {
		o = &object{vals: map[string]json.RawMessage{}}
	}
	hooks, err := parseObject(o.vals["hooks"])
	if err != nil {
		return fmt.Errorf("%s: \"hooks\" is not an object; nothing written", file)
	}
	var groups []json.RawMessage
	if raw, ok := hooks.vals[HookEvent]; ok {
		if json.Unmarshal(raw, &groups) != nil {
			return fmt.Errorf("%s: \"hooks\".%q is not a list; nothing written", file, HookEvent)
		}
	}
	replaced := false
	for i, g := range groups {
		go_, err := parseObject(g)
		if err != nil {
			continue
		}
		var hs []json.RawMessage
		if json.Unmarshal(go_.vals["hooks"], &hs) != nil {
			continue
		}
		for j, h := range hs {
			ho, err := parseObject(h)
			if err != nil {
				continue
			}
			var c string
			if json.Unmarshal(ho.vals["command"], &c) != nil || !isMapHook(c) {
				continue
			}
			ho.set("command", jsonString(command))
			hs[j] = ho.marshal()
			replaced = true
		}
		if replaced {
			go_.set("hooks", joinRaw(hs))
			groups[i] = go_.marshal()
			break
		}
	}
	if !replaced {
		groups = append(groups, hookGroup(command))
	}
	hooks.set(HookEvent, joinRaw(groups))
	o.set("hooks", hooks.marshal())
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return writeFile(file, indent(o.marshal()))
}

// HookAddition is what install shows before it writes a hook: the entry
// it adds, as it will appear in the file.
func HookAddition(command string) string {
	return string(bytes.TrimRight(indent(hookGroup(command)), "\n"))
}

// hookTargets lists the hook files an install writes, each once: the
// files of the agents it installs for that have a session-start hook.
// --path installs a skill only, for an agent giraffe does not know.
func hookTargets(o Options, agents []Agent, home, repo string) ([]string, error) {
	if o.HasPath {
		return nil, nil
	}
	scope := Global
	if o.Local {
		scope = Local
	}
	pick := agents
	if o.HasAgent {
		a, _ := Find(agents, o.Agent)
		pick = []Agent{a}
	}
	var out []string
	seen := map[string]bool{}
	for _, a := range pick {
		f, err := a.hookFile(scope, home, repo)
		if err != nil {
			return nil, err
		}
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out, nil
}

// codexHook reports whether file is one of Codex's hook files, which
// Codex runs only after the person trusts them.
func codexHook(file string) bool {
	return filepath.Base(file) == "hooks.json" && filepath.Base(filepath.Dir(file)) == ".codex"
}

// showHooks prints what writing the hook would do to each file and
// returns the files it would change: a file that already runs this
// giraffe's map is named and left alone; a file that cannot be edited is
// reported and left alone (bad is set).
func (env *Env) showHooks(files []string) (todo []string, bad bool) {
	for _, f := range files {
		st, have, err := stateOf(f, env.Command)
		switch {
		case err != nil:
			env.fail("%v", err)
			bad = true
		case st == HookCurrent:
			env.printf("%s already runs giraffe map when a session starts\n", f)
		case st == HookOther:
			env.printf("giraffe will change the session-start hook in %s from\n  %s\nto\n  %s\n", f, have, env.Command)
			todo = append(todo, f)
		default:
			env.printf("giraffe will add a session-start hook to %s, under \"hooks\".%q:\n", f, HookEvent)
			for _, l := range strings.Split(HookAddition(env.Command), "\n") {
				env.printf("  %s\n", l)
			}
			env.printf("  (nothing else in the file changes)\n")
			todo = append(todo, f)
		}
	}
	return todo, bad
}

// writeHooks writes the hook into each file and records it.
func (env *Env) writeHooks(files []string) int {
	if len(files) == 0 {
		return 0
	}
	list := Load(env.CfgDir)
	code := 0
	for _, f := range files {
		if err := writeHook(f, env.Command); err != nil {
			env.fail("%v", err)
			code = 1
			continue
		}
		list.SetHook(f, env.Command)
		env.printf("wrote the session-start hook in %s\n", f)
		if codexHook(f) {
			env.printf("Codex runs it once you trust it: open /hooks in Codex and review it\n")
		}
	}
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		code = 1
	}
	return code
}

// strayHooks are the agents' hook files that hold a giraffe map hook the
// list does not have.
func (env *Env) strayHooks(agents []Agent, list *List, repo string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range agents {
		for _, s := range []Scope{Global, Local} {
			if s == Local && repo == "" {
				continue
			}
			f, err := a.hookFile(s, env.Home, repo)
			if err != nil || f == "" || seen[f] || list.Has(f) {
				continue
			}
			seen[f] = true
			if _, have, err := readHook(f); err == nil && have != "" {
				out = append(out, f)
			}
		}
	}
	return out
}
