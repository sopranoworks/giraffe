package skillinst

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// File is the skill's file name in every destination.
const File = "SKILL.md"

// Env is what install and update work with: the skill to write, where
// the global configuration lives, who the person is, and the terminal.
type Env struct {
	Skill []byte
	// Companions are skills written beside Skill wherever it goes into
	// an agent's skills directory, each in its own directory under the
	// same parent: rewritten when Skill is, removed when
	// it is. They are not entries of their own in the install list.
	Companions []Companion
	// DPGo is the /dp:go skill, which the dp plugin
	// carries; nil, and no such plugin is offered, when there is none.
	DPGo []byte
	// Command is the session-start hook's command for this giraffe
	// (HookCommand); "" when it cannot be named, and no hook is written.
	Command string
	// LSPCommand is the language server plugin's command for this
	// giraffe, "" when it cannot be named and no plugin
	// is written; LSPLanguages maps the extensions it answers for to
	// their LSP language identifiers.
	LSPCommand   string
	LSPLanguages map[string]string
	// MCPCommand is the MCP server's command for this giraffe, "" when it cannot be named and no server is written.
	MCPCommand string
	CfgDir     string
	Home       string
	RepoDir    func() string // the repository root of the current directory, "" outside one
	In         *bufio.Reader
	Out        io.Writer
	Err        io.Writer
}

// Companion is a skill written beside giraffe's own: its directory
// name, which is its frontmatter name, and its text.
type Companion struct {
	Name string
	Text []byte
}

// companionPaths are the companions' files beside the skill at f, when
// f is giraffe's skill in a directory of its own name — an agent's
// skills directory; none for a --path destination.
func (env *Env) companionPaths(f string) []string {
	dir := filepath.Dir(f)
	if b := filepath.Base(dir); b != SkillName && b != OldSkillName {
		return nil
	}
	var out []string
	for _, c := range env.Companions {
		out = append(out, filepath.Join(filepath.Dir(dir), c.Name, File))
	}
	return out
}

// writeCompanions writes the companions beside the skill at f.
func (env *Env) writeCompanions(f string) error {
	for i, p := range env.companionPaths(f) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := writeFile(p, env.Companions[i].Text); err != nil {
			return err
		}
		env.printf("wrote %s\n", p)
	}
	return nil
}

// Options are install's: what was given, as given. Scope and Where are
// told apart from their defaults so a conflict is one that was typed.
type Options struct {
	Global, Local bool
	Agent         string
	Path          string
	HasAgent      bool
	HasPath       bool
}

// ParseOptions reads the arguments after `install`.
func ParseOptions(args []string) (Options, error) {
	var o Options
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--global":
			o.Global = true
		case "--local":
			o.Local = true
		case "--agent", "--path":
			if i+1 >= len(args) {
				return o, fmt.Errorf("%s takes a value", args[i])
			}
			if args[i] == "--agent" {
				if o.HasAgent {
					return o, fmt.Errorf("--agent given twice; one agent, or none for every agent")
				}
				o.Agent, o.HasAgent = args[i+1], true
			} else {
				if o.HasPath {
					return o, fmt.Errorf("--path given twice")
				}
				o.Path, o.HasPath = args[i+1], true
			}
			i++
		default:
			return o, fmt.Errorf("install takes --global | --local, --agent <name>, --path <dir>; not %q", args[i])
		}
	}
	return o, nil
}

// Validate rejects the combinations that contradict each other.
func (o Options) Validate(agents []Agent) error {
	switch {
	case o.Global && o.Local:
		return fmt.Errorf("--global and --local cannot be given together")
	case o.HasPath && o.HasAgent:
		return fmt.Errorf("--path and --agent cannot be given together")
	case o.HasPath && (o.Global || o.Local):
		return fmt.Errorf("--path cannot be combined with --global or --local")
	case o.HasAgent:
		if _, ok := Find(agents, o.Agent); !ok {
			return fmt.Errorf("unknown agent %q; known: %s", o.Agent, Names(agents))
		}
	}
	return nil
}

func (e *Env) printf(format string, a ...any) { fmt.Fprintf(e.Out, format, a...) }

// fail prints one line to the error stream.
func (e *Env) fail(format string, a ...any) { fmt.Fprintf(e.Err, "giraffe: "+format+"\n", a...) }

// ask prints prompt and reads y or n. Anything but y/yes — including
// the end of input — is no.
func (e *Env) ask(prompt string) bool {
	e.printf("%s [y/n] ", prompt)
	line, _ := e.In.ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" {
		e.printf("\n")
	}
	return line == "y" || line == "yes"
}

// targets lists the SKILL.md files an install writes, each once.
func targets(o Options, agents []Agent, home, repo string) ([]string, error) {
	scope := Global
	if o.Local {
		scope = Local
	}
	var dirs []string
	switch {
	case o.HasPath:
		abs, err := filepath.Abs(o.Path)
		if err != nil {
			return nil, err
		}
		dirs = []string{abs}
	case o.HasAgent:
		a, _ := Find(agents, o.Agent)
		d, err := a.Dir(scope, home, repo)
		if err != nil {
			return nil, err
		}
		dirs = []string{d}
	default:
		for _, a := range agents {
			d, err := a.Dir(scope, home, repo)
			if err != nil {
				return nil, err
			}
			dirs = append(dirs, d)
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		p := filepath.Join(d, File)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, nil
}

// Install writes the skill where o says, asking where the choice is
// giraffe's (every agent) or an existing skill would be overwritten,
// and records each destination it wrote. It returns the exit code.
func Install(env *Env, o Options) int {
	agents, err := Agents(env.CfgDir)
	if err != nil {
		env.fail("%v", err)
		return 1
	}
	if err := o.Validate(agents); err != nil {
		env.fail("%v", err)
		return 2
	}
	repo := ""
	if o.Local {
		if repo = env.RepoDir(); repo == "" {
			env.fail("--local needs a repository, and this is not inside one")
			return 2
		}
	}
	files, err := targets(o, agents, env.Home, repo)
	if err != nil {
		env.fail("%v", err)
		return 2
	}
	var hooks []string
	if env.Command != "" {
		if hooks, err = hookTargets(o, agents, env.Home, repo); err != nil {
			env.fail("%v", err)
			return 2
		}
	}
	plugin := env.pluginOffered(o, agents)
	mcp := env.mcpOffered(o, agents)
	// For Claude Code at the person's own scope the dp plugin takes the
	// skill's place: find-code is not written into Claude Code's skills
	// directory beside it.
	dpPlugin := env.dpPluginOffered(o, agents)
	claudeSkill := ""
	if dpPlugin {
		claudeSkill = env.claudeSkill(agents)
	}
	if !o.HasAgent && !o.HasPath {
		if dpPlugin {
			files = without(files, claudeSkill)
		}
		if len(files) > 0 {
			env.printf("giraffe will write its skill to:\n")
			for _, f := range files {
				env.printf("  %s\n", f)
			}
		}
		dpPlugin = dpPlugin && env.showDPPlugin()
		todo, bad := env.showHooks(hooks)
		plugin = plugin && env.showPlugin()
		mcp = mcp && env.showMCP()
		if !env.ask("Install?") {
			env.printf("nothing written\n")
			return 0
		}
		code := 0
		if len(files) > 0 {
			code = env.write(files, true)
			env.noteOld(files)
		}
		if dpPlugin {
			if c := env.writeDPPluginAndRecord(claudeSkill); c != 0 {
				code = c
			}
		}
		if c := env.writeHooks(todo); c != 0 || bad {
			code = 1
		}
		if plugin {
			if c := env.writePluginAndRecord(); c != 0 {
				code = c
			}
		}
		if mcp {
			if c := env.writeMCPAndRecord(); c != 0 {
				code = c
			}
		}
		return code
	}
	// The dp plugin goes into the person's Claude Code settings, so it is
	// asked about first, on its own; taken, the find-code skill is not
	// written for Claude Code too.
	code := 0
	if dpPlugin && env.showDPPlugin() {
		if env.ask("Add the /dp:go plugin?") {
			if c := env.writeDPPluginAndRecord(claudeSkill); c != 0 {
				code = c
			}
			files = without(files, claudeSkill)
		} else {
			env.printf("dp plugin not written\n")
		}
	} else if dpPlugin {
		files = without(files, claudeSkill)
	}
	if len(files) > 0 {
		if c := env.write(files, true); c != 0 {
			code = c
		}
		env.noteOld(files)
	}
	// With --agent the skill is written without a question unless one is
	// already there; the hook goes into the person's own settings, so
	// what it adds is shown and asked about every time.
	if todo, bad := env.showHooks(hooks); len(todo) > 0 || bad {
		if bad {
			code = 1
		}
		if len(todo) > 0 {
			if env.ask("Add the hook?") {
				if c := env.writeHooks(todo); c != 0 {
					code = c
				}
			} else {
				env.printf("hook not written\n")
			}
		}
	}
	// The plugin goes into the person's Claude Code settings too, so it
	// is asked about on its own, as the hook is.
	if plugin && env.showPlugin() {
		if env.ask("Add the language server plugin?") {
			if c := env.writePluginAndRecord(); c != 0 {
				code = c
			}
		} else {
			env.printf("plugin not written\n")
		}
	}
	// The MCP server goes into the person's ~/.claude.json, and is asked
	// about on its own too.
	if mcp && env.showMCP() {
		if env.ask("Add the MCP server?") {
			if c := env.writeMCPAndRecord(); c != 0 {
				code = c
			}
		} else {
			env.printf("MCP server not written\n")
		}
	}
	return code
}

// write puts the skill at each file, asking first about one that is
// already there when askExisting, and records what it wrote.
func (env *Env) write(files []string, askExisting bool) int {
	list := Load(env.CfgDir)
	code := 0
	wrote := 0
	for _, f := range files {
		if _, err := os.Stat(f); err == nil && askExisting {
			if !env.ask(fmt.Sprintf("%s already holds a skill. Overwrite?", f)) {
				env.printf("kept %s\n", f)
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err == nil {
			err = writeFile(f, env.Skill)
			if err == nil {
				list.Set(f, env.Skill)
				env.printf("wrote %s\n", f)
				if err := env.writeCompanions(f); err != nil {
					env.fail("%v", err)
					code = 1
				}
				wrote++
				continue
			}
		}
		env.fail("write %s failed", f)
		code = 1
	}
	if wrote > 0 {
		if err := list.Save(); err != nil {
			env.fail("the install list could not be written: %v", err)
			code = 1
		}
	}
	if wrote == 0 && code == 0 {
		env.printf("nothing written\n")
	}
	return code
}

// isGiraffeSkill reports whether b is a skill whose frontmatter names
// giraffe's skill: name: find-code, or the older name: giraffe.
func isGiraffeSkill(b []byte) bool {
	lines := strings.Split(string(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return false
	}
	for _, l := range lines[1:] {
		l = strings.TrimSpace(l)
		if l == "---" {
			return false
		}
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "name" {
			n := strings.Trim(strings.TrimSpace(v), `"'`)
			return n == SkillName || n == OldSkillName
		}
	}
	return false
}

// renamed is where the skill at path goes under its new name, when path
// is the old name's place at a built-in agent's destination —
// <...>/.claude/skills/giraffe/SKILL.md or <...>/.agents/skills/giraffe/SKILL.md
// A destination the person configured is theirs and
// keeps its path.
func renamed(path string) (string, bool) {
	dir := filepath.Dir(path)
	skills := filepath.Dir(dir)
	if filepath.Base(path) != File || filepath.Base(dir) != OldSkillName || filepath.Base(skills) != "skills" {
		return "", false
	}
	if a := filepath.Base(filepath.Dir(skills)); a != ".claude" && a != ".agents" {
		return "", false
	}
	return filepath.Join(skills, SkillName, File), true
}

// retire removes the skill giraffe wrote under its old name at old, now
// that it is at its new place, and old's directory when nothing else is
// in it; the list loses old's entry.
func (env *Env) retire(old string) {
	if b, err := os.ReadFile(old); err == nil && isGiraffeSkill(b) {
		if err := os.Remove(old); err != nil {
			env.fail("remove %s failed: %v", old, err)
			return
		}
		os.Remove(filepath.Dir(old)) // only when empty
		env.printf("removed %s (the skill is %s now)\n", old, SkillName)
	}
	list := Load(env.CfgDir)
	list.Drop(old)
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
	}
}

// moveRenamed writes the skill at the new place of each file that is at
// its old name's place, and retires the old file once the new one is
// written; the other files are written where they are.
func (env *Env) moveRenamed(files []string) int {
	var targets []string
	moves := map[string]string{}
	for _, f := range files {
		if n, ok := renamed(f); ok {
			moves[n] = f
			f = n
		}
		targets = append(targets, f)
	}
	code := env.write(targets, false)
	for n, old := range moves {
		if b, err := os.ReadFile(n); err == nil && bytes.Equal(b, env.Skill) {
			env.retire(old)
		}
	}
	return code
}

// noteOld says, for each file written, that the skill under its old name
// is still beside it, if it is: install writes the new name only, and
// leaves replacing the old one to update.
func (env *Env) noteOld(files []string) {
	for _, f := range files {
		old := filepath.Join(filepath.Dir(filepath.Dir(f)), OldSkillName, File)
		if _, ok := renamed(old); !ok {
			continue
		}
		if b, err := os.ReadFile(old); err == nil && isGiraffeSkill(b) {
			env.printf("the skill under its old name is still at %s; giraffe update replaces it\n", old)
		}
	}
}

// strays are the giraffe skills in an agent's own global and local
// destinations that the list does not have: installed by hand, or moved
// there.
func (env *Env) strays(agents []Agent, list *List, repo string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range agents {
		for _, s := range []Scope{Global, Local} {
			if s == Local && repo == "" {
				continue
			}
			d, err := a.Dir(s, env.Home, repo)
			if err != nil {
				continue
			}
			for i, p := range []string{filepath.Join(d, File), filepath.Join(filepath.Dir(d), OldSkillName, File)} {
				if seen[p] || list.Has(p) {
					continue
				}
				seen[p] = true
				if _, ok := renamed(p); i == 1 && !ok {
					continue // the old name's place counts only at a built-in destination
				}
				if b, err := os.ReadFile(p); err == nil && isGiraffeSkill(b) {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// Update rewrites the skill at every install in the list, asking once
// before it writes, and a second time about a giraffe skill an agent
// has that the list does not. With nothing in the list it does what
// install with no options does. It returns the exit code.
func Update(env *Env) int {
	agents, err := Agents(env.CfgDir)
	if err != nil {
		env.fail("%v", err)
		return 1
	}
	list := Load(env.CfgDir)
	code := 0

	// A hook the person took out of their settings is gone on purpose,
	// as a deleted skill is: its entry goes, and it is not put back.
	var hooks []Entry
	var hookTodo []string
	for _, e := range list.Entries {
		if !e.IsHook() {
			continue
		}
		if env.Command == "" {
			continue
		}
		st, have, err := stateOf(e.Path, env.Command)
		switch {
		case err != nil:
			env.fail("%v", err)
			code = 1
		case st == HookAbsent:
			list.Drop(e.Path)
			_ = list.Save()
		case st == HookCurrent:
			hooks = append(hooks, e)
		default:
			hooks = append(hooks, Entry{Path: e.Path, Command: have})
			hookTodo = append(hookTodo, e.Path)
		}
	}

	// The plugin is rewritten when what this giraffe writes differs from
	// what is installed; one the person disabled or removed is gone on
	// purpose, and its entry goes.
	pluginTodo := false
	for _, e := range list.Entries {
		if e.Plugin != PluginKey || env.LSPCommand == "" {
			continue
		}
		switch pluginState(env.Home, env.LSPCommand, env.LSPLanguages) {
		case PluginAbsent:
			list.Drop(e.Path)
			_ = list.Save()
		case PluginOther:
			pluginTodo = true
		}
	}

	// The dp plugin likewise: rewritten when the skill this giraffe
	// carries differs.
	dpPluginTodo := false
	for _, e := range list.Entries {
		if e.Plugin != DPPluginKey || len(env.DPGo) == 0 {
			continue
		}
		switch env.dpPluginState() {
		case PluginAbsent:
			list.Drop(e.Path)
			_ = list.Save()
		case PluginOther:
			dpPluginTodo = true
		}
	}

	// The MCP server likewise: rewritten when its command differs, its
	// entry dropped when the person took it out.
	mcpTodo := false
	for _, e := range list.Entries {
		if !e.IsMCP() || env.MCPCommand == "" {
			continue
		}
		switch mcpState(env.Home, env.MCPCommand) {
		case PluginAbsent:
			list.Drop(e.Path)
			_ = list.Save()
		case PluginOther:
			mcpTodo = true
		}
	}

	var skills []Entry
	for _, e := range list.Entries {
		if e.skill() {
			skills = append(skills, e)
		}
	}
	var plain, hand []string
	for _, e := range skills {
		shown := e.Path
		if n, ok := renamed(e.Path); ok {
			shown = e.Path + " -> " + n
		}
		if st := StateOf(e, env.Skill); st == Hand {
			hand = append(hand, shown)
		} else {
			plain = append(plain, shown+" ("+st.String()+")")
		}
	}
	if len(skills) > 0 || len(hookTodo) > 0 || pluginTodo || dpPluginTodo || mcpTodo {
		if len(skills) > 0 {
			env.printf("giraffe will rewrite its skill at:\n")
			for _, p := range plain {
				env.printf("  %s\n", p)
			}
			if len(hand) > 0 {
				env.printf("changed by hand, and overwritten too:\n")
				for _, p := range hand {
					env.printf("  %s\n", p)
				}
			}
		}
		for _, h := range hooks {
			if contains(hookTodo, h.Path) {
				env.printf("and the session-start hook in %s, from\n  %s\nto\n  %s\n", h.Path, h.Command, env.Command)
			}
		}
		if pluginTodo {
			env.printf("and the language server plugin %s, to run\n  %s lsp\n", PluginKey, env.LSPCommand)
		}
		if dpPluginTodo {
			env.printf("and the plugin %s, with this giraffe's /%s:%s skill\n", DPPluginKey, DPPluginName, dpSkill)
		}
		if mcpTodo {
			env.printf("and the MCP server %s, to run\n  %s mcp\n", MCPServer, env.MCPCommand)
		}
		if env.ask("Update?") {
			var files []string
			for _, e := range skills {
				files = append(files, e.Path)
			}
			if len(files) > 0 {
				if c := env.moveRenamed(files); c != 0 {
					code = c
				}
			}
			if c := env.writeHooks(hookTodo); c != 0 {
				code = c
			}
			if pluginTodo {
				if c := env.writePluginAndRecord(); c != 0 {
					code = c
				}
			}
			if dpPluginTodo {
				if c := env.writeDPPluginAndRecord(""); c != 0 {
					code = c
				}
			}
			if mcpTodo {
				if c := env.writeMCPAndRecord(); c != 0 {
					code = c
				}
			}
		} else {
			env.printf("nothing written\n")
		}
	}

	repo := env.RepoDir()
	stray := env.strays(agents, list, repo)
	var strayHooks []string
	if env.Command != "" {
		strayHooks = env.strayHooks(agents, list, repo)
	}
	taken := 0
	if len(stray) > 0 || len(strayHooks) > 0 {
		env.printf("a giraffe skill or hook the install list does not have:\n")
		for _, p := range append(append([]string{}, stray...), strayHooks...) {
			if n, ok := renamed(p); ok {
				p += " -> " + n
			}
			env.printf("  %s\n", p)
		}
		if env.ask("Take them into the list and update them?") {
			if len(stray) > 0 {
				if c := env.moveRenamed(stray); c != 0 {
					code = c
				}
			}
			if c := env.writeHooks(strayHooks); c != 0 {
				code = c
			}
			taken = len(stray) + len(strayHooks)
		}
	}

	if len(list.Entries) == 0 && taken == 0 {
		return Install(env, Options{})
	}
	return code
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
