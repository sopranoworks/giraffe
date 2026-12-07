package skill

import (
	"bytes"
	"os"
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
