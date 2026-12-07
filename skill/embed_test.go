package skill

import (
	"bytes"
	"os"
	"regexp"
	"testing"
)

// The embedded text is the file in the repository, and it is a skill
// named find-code.
func TestText_IsSKILLmd(t *testing.T) {
	disk, err := os.ReadFile("SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk, Text) {
		t.Fatal("embedded text differs from SKILL.md")
	}
	if !bytes.HasPrefix(Text, []byte("---\nname: find-code\n")) {
		t.Fatalf("SKILL.md does not open with the find-code frontmatter: %q", Text[:40])
	}
}

// The embedded /dp:go is the file in the repository; the person types
// it, the model never picks it, and its first lines run giraffe find on
// the task's words, passed through a quoted here-document.
func TestDPGo_IsTheSkill(t *testing.T) {
	disk, err := os.ReadFile("dp-go/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk, DPGo) {
		t.Fatal("embedded text differs from dp-go/SKILL.md")
	}
	for _, want := range []string{"---\nname: go\n", "\ndisable-model-invocation: true\n", "\nallowed-tools: Bash(giraffe *)\n",
		"---\n\n```!\ngiraffe --stdin find <<'GIRAFFE_TASK'\n$ARGUMENTS\nGIRAFFE_TASK\n```\n"} {
		if !bytes.Contains(DPGo, []byte(want)) {
			t.Errorf("dp-go/SKILL.md lacks %q", want)
		}
	}
	if n := bytes.Count(DPGo, []byte("$ARGUMENTS")); n != 1 {
		t.Errorf("$ARGUMENTS appears %d times; once, inside the here-document", n)
	}
}

// The embedded list-declarations skill is the file in the repository,
// and holds nothing Claude Code would substitute in its body.
func TestListDeclarations_IsTheSkill(t *testing.T) {
	disk, err := os.ReadFile("list-declarations/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk, ListDeclarations) {
		t.Fatal("embedded text differs from list-declarations/SKILL.md")
	}
	// Claude Code puts the skill's arguments in place of $ARGUMENTS, $0,
	// $1, ... in the body: an awk field like $1 in an example would
	// reach the agent as the words it passed.
	if regexp.MustCompile(`\$(ARGUMENTS|[0-9])`).Match(ListDeclarations) {
		t.Error("list-declarations/SKILL.md holds $ARGUMENTS or $<digit>, which Claude Code substitutes")
	}
	if !bytes.HasPrefix(ListDeclarations, []byte("---\nname: list-declarations\n")) {
		t.Fatalf("no list-declarations frontmatter: %q", ListDeclarations[:40])
	}
}
