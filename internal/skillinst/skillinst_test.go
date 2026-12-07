package skillinst

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var skillText = []byte("---\nname: find-code\ndescription: d\n---\nbody\n")

type fixture struct {
	t    *testing.T
	home string
	repo string
	cfg  string
	out  bytes.Buffer
	err  bytes.Buffer
}

func newFixture(t *testing.T) *fixture {
	root := t.TempDir()
	f := &fixture{t: t, home: filepath.Join(root, "home"), repo: filepath.Join(root, "repo"), cfg: filepath.Join(root, "cfg")}
	for _, d := range []string{f.home, f.repo, f.cfg} {
		os.MkdirAll(d, 0o755)
	}
	return f
}

func (f *fixture) env(answers string, skill []byte) *Env {
	f.out.Reset()
	f.err.Reset()
	return &Env{Skill: skill, CfgDir: f.cfg, Home: f.home, RepoDir: func() string { return f.repo }, In: bufio.NewReader(strings.NewReader(answers)), Out: &f.out, Err: &f.err}
}

func (f *fixture) file(p string) string { return filepath.Join(f.home, p) }

func TestBuiltinAgents_AndConfigured(t *testing.T) {
	f := newFixture(t)
	as, err := Agents(f.cfg)
	if err != nil || Names(as) != "claude, codex" {
		t.Fatalf("%v %v", as, err)
	}
	os.WriteFile(filepath.Join(f.cfg, "agents"), []byte("# c\ncursor ~/.cursor/s/giraffe .cursor/s/giraffe\nclaude \"~/my claude/giraffe\" .mc/giraffe\n"), 0o644)
	as, err = Agents(f.cfg)
	if err != nil || Names(as) != "claude, codex, cursor" {
		t.Fatalf("%v %v", as, err)
	}
	c, _ := Find(as, "claude")
	g, _ := c.Dir(Global, f.home, f.repo)
	l, _ := c.Dir(Local, f.home, f.repo)
	if g != filepath.Join(f.home, "my claude/giraffe") || l != filepath.Join(f.repo, ".mc/giraffe") {
		t.Fatalf("claude replaced: %s %s", g, l)
	}
	for _, bad := range []string{"x only-two\n", "x /abs ../up\n", "x rel/global .l\n", "bad!name /a .b\n", "x /a /abs\n"} {
		os.WriteFile(filepath.Join(f.cfg, "agents"), []byte(bad), 0o644)
		if _, err := Agents(f.cfg); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestOptions_Conflicts(t *testing.T) {
	as := Builtin()
	for args, want := range map[string]string{
		"--global --local":         "--global and --local",
		"--path x --agent claude":  "--path and --agent",
		"--path x --global":        "--path cannot be combined",
		"--path x --local":         "--path cannot be combined",
		"--agent nope":             "unknown agent",
		"--agent claude --agent x": "twice",
		"--bogus":                  "install takes",
		"--agent":                  "takes a value",
	} {
		o, err := ParseOptions(strings.Fields(args))
		if err == nil {
			err = o.Validate(as)
		}
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: err = %v, want one line containing %q", args, err, want)
		}
	}
	if o, err := ParseOptions([]string{"--local", "--agent", "codex"}); err != nil || o.Validate(as) != nil {
		t.Errorf("a valid combination was rejected: %v", err)
	}
}

func TestInstall_WritesRecordsAndNeverInstructionFiles(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.env("", skillText), Options{HasAgent: true, Agent: "claude"}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if b, _ := os.ReadFile(f.file(".claude/skills/find-code/SKILL.md")); !bytes.Equal(b, skillText) {
		t.Fatal("not written")
	}
	// Again to the same place, confirmed: one entry, rewritten.
	if c := Install(f.env("y\n", skillText), Options{HasAgent: true, Agent: "claude"}); c != 0 {
		t.Fatal(c)
	}
	if !strings.Contains(f.out.String(), "already holds a skill") {
		t.Fatalf("not asked: %q", f.out.String())
	}
	if n := len(Load(f.cfg).Entries); n != 1 {
		t.Fatalf("entries = %d", n)
	}
	// The default asks, and n writes nothing.
	if c := Install(f.env("n\n", skillText), Options{Local: true}); c != 0 {
		t.Fatal(c)
	}
	if _, err := os.Stat(filepath.Join(f.repo, ".claude")); err == nil {
		t.Fatal("answering n wrote")
	}
	// Local, every agent, y.
	Install(f.env("y\n", skillText), Options{Local: true})
	for _, p := range []string{".claude/skills/find-code/SKILL.md", ".agents/skills/find-code/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(f.repo, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	filepath.Walk(filepath.Dir(f.repo), func(p string, i os.FileInfo, _ error) error {
		if b := strings.ToLower(filepath.Base(p)); b == "agents.md" || b == "claude.md" {
			t.Errorf("an instruction file was written: %s", p)
		}
		return nil
	})
}

func TestStates_AndDropOfMissing(t *testing.T) {
	f := newFixture(t)
	old := []byte("---\nname: find-code\n---\nolder\n")
	Install(f.env("", old), Options{HasAgent: true, Agent: "claude"})
	Install(f.env("", old), Options{HasAgent: true, Agent: "codex"})
	Install(f.env("", skillText), Options{HasPath: true, Path: filepath.Join(f.repo, "p")})
	st := map[string]State{}
	for _, e := range Load(f.cfg).Entries {
		st[filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(e.Path))))] = StateOf(e, skillText)
	}
	if st[".claude"] != Stale || st[".agents"] != Stale {
		t.Fatalf("states = %v", st)
	}
	if n := NotCurrent(f.cfg, skillText); n != 2 {
		t.Fatalf("NotCurrent = %d", n)
	}
	os.WriteFile(f.file(".claude/skills/find-code/SKILL.md"), []byte("mine"), 0o644)
	var hand int
	for _, e := range Load(f.cfg).Entries {
		if StateOf(e, skillText) == Hand {
			hand++
		}
	}
	if hand != 1 {
		t.Fatalf("hand = %d", hand)
	}
	os.Remove(f.file(".agents/skills/find-code/SKILL.md"))
	if n := len(Load(f.cfg).Entries); n != 2 {
		t.Fatalf("a deleted file's entry was not dropped: %d", n)
	}
	// Dropped for good: update does not recreate it.
	Update(f.env("y\n", skillText))
	if _, err := os.Stat(f.file(".agents/skills/find-code/SKILL.md")); err == nil {
		t.Fatal("update recreated a deleted skill")
	}
}

func TestUpdate(t *testing.T) {
	f := newFixture(t)
	old := []byte("---\nname: find-code\n---\nolder\n")
	Install(f.env("", old), Options{HasAgent: true, Agent: "claude"})
	os.WriteFile(f.file(".claude/skills/find-code/SKILL.md"), []byte("---\nname: find-code\n---\nmine\n"), 0o644)
	// Hand-changed: listed apart, kept on n.
	Update(f.env("n\nn\n", skillText))
	if !strings.Contains(f.out.String(), "changed by hand") {
		t.Fatalf("out = %q", f.out.String())
	}
	if b, _ := os.ReadFile(f.file(".claude/skills/find-code/SKILL.md")); !strings.Contains(string(b), "mine") {
		t.Fatal("overwritten without a y")
	}
	Update(f.env("y\n", skillText))
	if b, _ := os.ReadFile(f.file(".claude/skills/find-code/SKILL.md")); !bytes.Equal(b, skillText) {
		t.Fatal("not updated on y")
	}
	if n := NotCurrent(f.cfg, skillText); n != 0 {
		t.Fatalf("NotCurrent = %d", n)
	}
}

// TestUpdate_NamesAHandPlacedSkill_AndAnEmptyListInstalls: update
// rewrites what the install list records and nothing else; a giraffe
// skill an agent has that the list does not is named and left as it is,
// and a skill that is not giraffe's is not named. With an empty list,
// update does what install does.
func TestUpdate_NamesAHandPlacedSkill_AndAnEmptyListInstalls(t *testing.T) {
	f := newFixture(t)
	hand := []byte("---\nname: find-code\n---\nhand\n")
	os.MkdirAll(f.file(".agents/skills/find-code"), 0o755)
	os.WriteFile(f.file(".agents/skills/find-code/SKILL.md"), hand, 0o644)
	os.MkdirAll(f.file(".claude/skills/find-code"), 0o755)
	os.WriteFile(f.file(".claude/skills/find-code/SKILL.md"), []byte("---\nname: other\n---\nnot ours\n"), 0o644)
	list := Load(f.cfg)
	list.Set(f.file(".claude/skills/find-code/SKILL.md"), []byte("x")) // something listed, so update does not install
	list.Save()
	Update(f.env("n\n", skillText))
	if !strings.Contains(f.out.String(), "not in the install list, left as it is: "+f.file(".agents/skills/find-code/SKILL.md")) {
		t.Fatalf("out = %q", f.out.String())
	}
	if b, _ := os.ReadFile(f.file(".agents/skills/find-code/SKILL.md")); !bytes.Equal(b, hand) || Load(f.cfg).Has(f.file(".agents/skills/find-code/SKILL.md")) {
		t.Fatal("a skill the list does not have was rewritten or taken into the list")
	}
	// Empty list: behaves as install with no options.
	g := newFixture(t)
	Update(g.env("y\n", skillText))
	if !strings.Contains(g.out.String(), "giraffe will write its skills to") || len(Load(g.cfg).Entries) != 2 {
		t.Fatalf("out = %q entries = %v", g.out.String(), Load(g.cfg).Entries)
	}
}

// TestUpdate_ReplacesTheOldNamedSkill: a skill giraffe
// wrote under its old name, giraffe, at a built-in agent's destination,
// in the list, is replaced by the skill under its new
// name, find-code: the new one is written beside it, the old one and its
// directory go, and the list holds the new path only. A skill at a
// destination the person configured keeps its path; install writes the
// new name and says the old one is still there. One placed by hand is
// not in the list, and update names it and leaves it.
func TestUpdate_ReplacesTheOldNamedSkill(t *testing.T) {
	f := newFixture(t)
	old := []byte("---\nname: giraffe\ndescription: d\n---\nolder\n")
	oldClaude := f.file(".claude/skills/giraffe/SKILL.md")
	os.MkdirAll(filepath.Dir(oldClaude), 0o755)
	os.WriteFile(oldClaude, old, 0o644)
	list := Load(f.cfg)
	list.Set(oldClaude, old)
	list.Save()
	oldCodex := f.file(".agents/skills/giraffe/SKILL.md") // by hand, not in the list
	os.MkdirAll(filepath.Dir(oldCodex), 0o755)
	os.WriteFile(oldCodex, old, 0o644)

	// Install writes the new name only, and says the old one is there.
	if c := Install(f.env("", skillText), Options{HasAgent: true, Agent: "claude"}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if !strings.Contains(f.out.String(), "still at "+oldClaude) {
		t.Fatalf("install did not mention the old skill:\n%s", f.out.String())
	}
	if _, err := os.Stat(oldClaude); err != nil {
		t.Fatal("install removed the old skill")
	}

	if c := Update(f.env("y\n", skillText)); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if !strings.Contains(f.out.String(), oldClaude+" -> "+f.file(".claude/skills/find-code/SKILL.md")) {
		t.Fatalf("update did not show the move:\n%s", f.out.String())
	}
	if _, err := os.Stat(filepath.Dir(oldClaude)); err == nil {
		t.Errorf("%s is still there", filepath.Dir(oldClaude))
	}
	if b, _ := os.ReadFile(oldCodex); !bytes.Equal(b, old) || !strings.Contains(f.out.String(), "left as it is: "+oldCodex) {
		t.Errorf("the hand-placed old skill was changed, or not named:\n%s", f.out.String())
	}
	var paths []string
	for _, e := range Load(f.cfg).Entries {
		paths = append(paths, e.Path)
		if b, _ := os.ReadFile(e.Path); !bytes.Equal(b, skillText) {
			t.Errorf("%s is not the new skill", e.Path)
		}
	}
	if strings.Join(paths, " ") != f.file(".claude/skills/find-code/SKILL.md") {
		t.Fatalf("entries = %v", paths)
	}

	// A configured destination named giraffe is the person's: kept.
	g := newFixture(t)
	os.WriteFile(filepath.Join(g.cfg, "agents"), []byte("cursor ~/.cursor/skills/giraffe .cursor/skills/giraffe\n"), 0o644)
	Install(g.env("", old), Options{HasAgent: true, Agent: "cursor"})
	Update(g.env("y\n", skillText))
	if b, _ := os.ReadFile(g.file(".cursor/skills/giraffe/SKILL.md")); !bytes.Equal(b, skillText) {
		t.Fatalf("the configured destination was not updated in place: %q", b)
	}
}
