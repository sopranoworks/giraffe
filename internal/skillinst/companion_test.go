package skillinst

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

var companionText = []byte("---\nname: list-declarations\ndescription: d\n---\nbody\n")

func (f *fixture) companionEnv(answers string) *Env {
	e := f.env(answers, skillText)
	e.Companions = []Companion{{Name: "list-declarations", Text: companionText}}
	return e
}

// A companion skill is written beside find-code in the agent's skills
// directory, is recorded as an entry of its own in the install list, and
// goes on uninstall; a --path destination gets none.
func TestCompanion_WrittenBesideAndRemovedWith(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.companionEnv(""), Options{Global: true, Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	comp := f.file(".claude/skills/list-declarations/SKILL.md")
	if b, _ := os.ReadFile(comp); !bytes.Equal(b, companionText) {
		t.Fatalf("companion = %q", b)
	}
	if l := Load(f.cfg); len(l.Entries) != 2 || !l.Has(comp) || l.Entries[1].Companion != "list-declarations" {
		t.Fatalf("install list = %+v, want find-code's and the companion's", l.Entries)
	}
	if c := Uninstall(f.companionEnv("")); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if exists(filepath.Dir(comp)) || exists(f.file(".claude/skills/find-code")) {
		t.Errorf("uninstall left a skill:\n%s", f.out.String())
	}

	elsewhere := filepath.Join(f.home, "x", "mine")
	if c := Install(f.companionEnv(""), Options{Path: elsewhere, HasPath: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if exists(filepath.Join(f.home, "x", "list-declarations")) {
		t.Errorf("a --path install wrote the companion")
	}
}

// A companion changed by hand is kept on uninstall.
func TestCompanion_ChangedByHandIsKept(t *testing.T) {
	f := newFixture(t)
	Install(f.companionEnv(""), Options{Global: true, Agent: "claude", HasAgent: true})
	comp := f.file(".claude/skills/list-declarations/SKILL.md")
	os.WriteFile(comp, []byte("mine"), 0o644)
	if c := Uninstall(f.companionEnv("")); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if b, _ := os.ReadFile(comp); string(b) != "mine" {
		t.Errorf("companion changed by hand: %q", b)
	}
}

// TestCompanion_WithTheDPPlugin: with --experimental dp, Claude Code gets
// the plugin in find-code's place and list-declarations all the same,
// recorded; uninstall removes it. A find-code an earlier install wrote
// goes, and its companion stays, recorded.
func TestCompanion_WithTheDPPlugin(t *testing.T) {
	f := newFixture(t)
	dp := Options{Agent: "claude", HasAgent: true, Experimental: Experiments{DP: true}}
	e := f.companionEnv("")
	e.DPGo = dpText
	if c := Install(e, dp); c != 0 {
		t.Fatal(c, f.err.String())
	}
	comp := f.file(".claude/skills/list-declarations/SKILL.md")
	if b, _ := os.ReadFile(comp); !bytes.Equal(b, companionText) || !Load(f.cfg).Has(comp) {
		t.Fatalf("list-declarations not written or not recorded: %q %+v", b, Load(f.cfg).Entries)
	}
	if exists(f.file(".claude/skills/find-code")) {
		t.Error("find-code was written beside the plugin")
	}
	e = f.companionEnv("")
	e.DPGo = dpText
	if c := Uninstall(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if exists(filepath.Dir(comp)) || len(Load(f.cfg).Entries) != 0 {
		t.Errorf("uninstall left list-declarations or an entry: %+v\n%s", Load(f.cfg).Entries, f.out.String())
	}

	// find-code first, then the plugin.
	g := newFixture(t)
	if c := Install(g.companionEnv(""), Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, g.err.String())
	}
	e = g.companionEnv("")
	e.DPGo = dpText
	if c := Install(e, dp); c != 0 {
		t.Fatal(c, g.err.String())
	}
	gcomp := g.file(".claude/skills/list-declarations/SKILL.md")
	if exists(g.file(".claude/skills/find-code/SKILL.md")) || !exists(gcomp) || !Load(g.cfg).Has(gcomp) {
		t.Fatalf("after the plugin: %+v\n%s", Load(g.cfg).Entries, g.out.String())
	}
	e = g.companionEnv("")
	e.DPGo = dpText
	Uninstall(e)
	if exists(gcomp) {
		t.Error("uninstall left list-declarations")
	}
}

// TestCompanion_Updated: a stale companion is rewritten by update and
// counted by NotCurrent until it is; one changed by hand is listed apart.
func TestCompanion_Updated(t *testing.T) {
	f := newFixture(t)
	Install(f.companionEnv(""), Options{Agent: "claude", HasAgent: true})
	newer := []byte("---\nname: list-declarations\ndescription: d\n---\nnewer\n")
	cs := []Companion{{Name: "list-declarations", Text: newer}}
	if n := NotCurrent(f.cfg, skillText, cs...); n != 1 {
		t.Fatalf("NotCurrent = %d, want 1", n)
	}
	e := f.companionEnv("y\n")
	e.Companions = cs
	if c := Update(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	comp := f.file(".claude/skills/list-declarations/SKILL.md")
	if b, _ := os.ReadFile(comp); !bytes.Equal(b, newer) {
		t.Errorf("not rewritten: %q\n%s", b, f.out.String())
	}
	if n := NotCurrent(f.cfg, skillText, cs...); n != 0 {
		t.Errorf("NotCurrent after update = %d", n)
	}
}
