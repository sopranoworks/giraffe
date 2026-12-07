package skillinst

import (
	"bufio"
	"bytes"
	"errors"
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
	// same parent, and each recorded in the install list as an entry of
	// its own: update rewrites it, uninstall removes it. Where the dp
	// plugin takes find-code's place they are written all the same.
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

// writeCompanions writes the companions beside the skill at f and
// records each in list.
func (env *Env) writeCompanions(f string, list *List) error {
	for i, p := range env.companionPaths(f) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := writeFile(p, env.Companions[i].Text); err != nil {
			return err
		}
		list.SetCompanion(p, env.Companions[i].Name, env.Companions[i].Text)
		env.printf("wrote %s\n", p)
	}
	return nil
}

// writeCompanionsAlone writes and records the companions beside the
// skill at f, which itself is not written: the dp plugin is in its place.
func (env *Env) writeCompanionsAlone(f string) int {
	if f == "" || len(env.companionPaths(f)) == 0 {
		return 0
	}
	list := Load(env.CfgDir)
	code := 0
	if err := env.writeCompanions(f, list); err != nil {
		env.fail("%v", err)
		code = 1
	}
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		code = 1
	}
	return code
}

// textFor is what giraffe writes at the skill entry e records: its own
// skill, or the companion's text; nil for a companion this giraffe does
// not carry.
func (env *Env) textFor(e Entry) []byte {
	if e.Companion != "" {
		return textOfCompanion(env.Companions, e.Companion)
	}
	return env.Skill
}

// Options are install's: what was given, as given. Scope and Where are
// told apart from their defaults so a conflict is one that was typed.
type Options struct {
	Global, Local bool
	Agent         string
	Path          string
	HasAgent      bool
	HasPath       bool
	// Experimental is what --experimental named. Without it install
	// writes the skills and nothing else.
	Experimental Experiments
}

// Experiments are the things install writes besides the skills. None has
// been shown to be used by an agent, so each is written only when the
// person names it with --experimental.
type Experiments struct {
	Hook bool // the session-start hook that runs giraffe map
	MCP  bool // giraffe mcp as a Claude Code MCP server
	DP   bool // the /dp:go plugin, in find-code's place for Claude Code
}

// ExperimentNames are the names --experimental takes, in the order help
// lists them.
var ExperimentNames = []string{"hook", "mcp", "dp"}

// Any reports whether anything experimental was named.
func (x Experiments) Any() bool { return x.Hook || x.MCP || x.DP }

// ErrHelp is what ParseOptions returns for --help: the caller prints
// InstallHelp.
var ErrHelp = errors.New("help")

// InstallHelp is `giraffe install --help`.
const InstallHelp = `giraffe install [--global | --local] [--agent <name> | --path <dir>]

Writes giraffe's two skills, find-code and list-declarations, where the
agents read skills, and records each file in the install list. Nothing
else is written, and nothing else is asked about.

  --global        the person's own skills directory (the default)
  --local         this repository's
  --agent <name>  one agent: claude, codex, or one configured in the
                  agents file; without it, every agent, asked first
  --path <dir>    a directory of your choice, for an agent giraffe does
                  not know

giraffe update rewrites what the install list records; giraffe
uninstall removes it.

Experimental (not shown to be used):

  --experimental <name>[,<name>...]
        hook  a session-start hook that runs giraffe map (Claude Code,
              Codex)
        mcp   giraffe mcp as an MCP server for Claude Code (global)
        dp    the /dp:go plugin for Claude Code (global); find-code is
              not written for Claude Code beside it
`

// ParseOptions reads the arguments after `install`.
func ParseOptions(args []string) (Options, error) {
	var o Options
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			return o, ErrHelp
		case "--global":
			o.Global = true
		case "--local":
			o.Local = true
		case "--agent", "--path", "--experimental":
			if i+1 >= len(args) {
				return o, fmt.Errorf("%s takes a value", args[i])
			}
			switch args[i] {
			case "--agent":
				if o.HasAgent {
					return o, fmt.Errorf("--agent given twice; one agent, or none for every agent")
				}
				o.Agent, o.HasAgent = args[i+1], true
			case "--path":
				if o.HasPath {
					return o, fmt.Errorf("--path given twice")
				}
				o.Path, o.HasPath = args[i+1], true
			default:
				if err := o.Experimental.add(args[i+1]); err != nil {
					return o, err
				}
			}
			i++
		default:
			return o, fmt.Errorf("install takes --global | --local, --agent <name>, --path <dir>, --experimental <name>; not %q", args[i])
		}
	}
	return o, nil
}

// add takes the comma-separated names of one --experimental.
func (x *Experiments) add(v string) error {
	for _, n := range strings.Split(v, ",") {
		switch strings.TrimSpace(n) {
		case "hook":
			x.Hook = true
		case "mcp":
			x.MCP = true
		case "dp":
			x.DP = true
		default:
			return fmt.Errorf("unknown experimental %q; known: %s", strings.TrimSpace(n), strings.Join(ExperimentNames, ", "))
		}
	}
	return nil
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

// Install writes the skills where o says, asking only where the choice
// is giraffe's (every agent) or an existing skill would be overwritten,
// and records each file it wrote. What --experimental names is written
// too, without a question: naming it is the asking. It returns the exit
// code.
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
	x := o.Experimental
	var hooks []string
	if x.Hook {
		switch {
		case o.HasPath:
			env.printf("experimental hook not written: --path installs a skill only\n")
		case env.Command == "":
			env.printf("experimental hook not written: this giraffe's path cannot be named\n")
		default:
			if hooks, err = hookTargets(o, agents, env.Home, repo); err != nil {
				env.fail("%v", err)
				return 2
			}
		}
	}
	mcp := x.MCP && env.mcpOffered(o, agents)
	if x.MCP && !mcp {
		env.printf("experimental mcp not written: it is for Claude Code at global scope\n")
	}
	// For Claude Code at the person's own scope the dp plugin takes the
	// skill's place: find-code is not written into Claude Code's skills
	// directory beside it.
	dpPlugin := x.DP && env.dpPluginOffered(o, agents)
	if x.DP && !dpPlugin {
		env.printf("experimental dp not written: it is for Claude Code at global scope\n")
	}
	claudeSkill := ""
	if dpPlugin {
		claudeSkill = env.claudeSkill(agents)
		files = without(files, claudeSkill)
	}
	if !o.HasAgent && !o.HasPath {
		if len(files) > 0 {
			env.printf("giraffe will write its skills to:\n")
			for _, f := range files {
				env.printf("  %s\n", f)
			}
		}
	}
	dpPlugin = dpPlugin && env.showDPPlugin()
	todo, bad := env.showHooks(hooks)
	mcp = mcp && env.showMCP()
	if !o.HasAgent && !o.HasPath && !env.ask("Install?") {
		env.printf("nothing written\n")
		return 0
	}
	code := 0
	if dpPlugin {
		if c := env.writeDPPluginAndRecord(claudeSkill); c != 0 {
			code = c
		}
		if c := env.writeCompanionsAlone(claudeSkill); c != 0 {
			code = c
		}
		env.experimental("the /dp:go plugin")
	}
	if len(files) > 0 {
		if c := env.write(files, true); c != 0 {
			code = c
		}
		env.noteOld(files)
	}
	if bad {
		code = 1
	}
	if len(todo) > 0 {
		if c := env.writeHooks(todo); c != 0 {
			code = c
		}
		env.experimental("the session-start hook")
	}
	if mcp {
		if c := env.writeMCPAndRecord(); c != 0 {
			code = c
		}
		env.experimental("the MCP server")
	}
	return code
}

// experimental says, in one line, that what was just written is an
// experiment.
func (env *Env) experimental(what string) {
	env.printf("experimental: %s has not been shown to be used by an agent; giraffe uninstall removes it\n", what)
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
				if err := env.writeCompanions(f, list); err != nil {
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

	// What an earlier giraffe wrote without --experimental is an
	// experiment all the same, and is marked so.
	marked := false
	for i, e := range list.Entries {
		if !e.Experimental && (e.IsHook() || e.IsMCP() || e.Plugin == DPPluginKey) {
			list.Entries[i].Experimental, marked = true, true
		}
	}
	if marked {
		_ = list.Save()
	}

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

	// The language server plugin is not offered any more: one an earlier
	// giraffe wrote is left as it is, and uninstall takes it out.
	for _, e := range list.Entries {
		if e.Plugin == PluginKey {
			env.printf("the language server plugin %s is not offered any more and is left as it is; giraffe uninstall removes it\n", PluginKey)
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
		if e.skill() && env.textFor(e) != nil {
			skills = append(skills, e)
		}
	}
	var plain, hand []string
	for _, e := range skills {
		shown := e.Path
		if n, ok := renamed(e.Path); ok {
			shown = e.Path + " -> " + n
		}
		if st := StateOf(e, env.textFor(e)); st == Hand {
			hand = append(hand, shown)
		} else {
			plain = append(plain, shown+" ("+st.String()+")")
		}
	}
	if len(skills) > 0 || len(hookTodo) > 0 || dpPluginTodo || mcpTodo {
		if len(skills) > 0 {
			env.printf("giraffe will rewrite its skills at:\n")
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
		if dpPluginTodo {
			env.printf("and the plugin %s, with this giraffe's /%s:%s skill\n", DPPluginKey, DPPluginName, dpSkill)
		}
		if mcpTodo {
			env.printf("and the MCP server %s, to run\n  %s mcp\n", MCPServer, env.MCPCommand)
		}
		if env.ask("Update?") {
			var files []string
			var companions []Entry
			for _, e := range skills {
				if e.Companion != "" {
					companions = append(companions, e)
				} else {
					files = append(files, e.Path)
				}
			}
			if len(files) > 0 {
				if c := env.moveRenamed(files); c != 0 {
					code = c
				}
			}
			if c := env.rewriteCompanions(companions); c != 0 {
				code = c
			}
			if c := env.writeHooks(hookTodo); c != 0 {
				code = c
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

	// Update rewrites what the list records and nothing else: a giraffe
	// skill the list does not have is named and left as it is.
	stray := env.strays(agents, list, env.RepoDir())
	for _, p := range stray {
		env.printf("not in the install list, left as it is: %s (giraffe install records it)\n", p)
	}
	if len(list.Entries) == 0 {
		return Install(env, Options{})
	}
	return code
}

// rewriteCompanions writes each companion entry's text at its path, when
// the file is not that text already (find-code's rewrite writes the
// companions beside it), and records it.
func (env *Env) rewriteCompanions(es []Entry) int {
	if len(es) == 0 {
		return 0
	}
	list := Load(env.CfgDir)
	code := 0
	for _, e := range es {
		text := env.textFor(e)
		if b, err := os.ReadFile(e.Path); err == nil && bytes.Equal(b, text) {
			list.SetCompanion(e.Path, e.Companion, text)
			continue
		}
		if err := writeFile(e.Path, text); err != nil {
			env.fail("write %s failed", e.Path)
			code = 1
			continue
		}
		list.SetCompanion(e.Path, e.Companion, text)
		env.printf("wrote %s\n", e.Path)
	}
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		code = 1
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
