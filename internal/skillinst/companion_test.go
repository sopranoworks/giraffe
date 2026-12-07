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
// directory, is not an entry of its own in the install list, and goes
// with find-code on uninstall; a --path destination gets none.
func TestCompanion_WrittenBesideAndRemovedWith(t *testing.T) {
	f := newFixture(t)
	if c := Install(f.companionEnv(""), Options{Global: true, Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	comp := f.file(".claude/skills/list-declarations/SKILL.md")
	if b, _ := os.ReadFile(comp); !bytes.Equal(b, companionText) {
		t.Fatalf("companion = %q", b)
	}
	if n := len(Load(f.cfg).Entries); n != 1 {
		t.Fatalf("install list has %d entries, want find-code's alone", n)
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
