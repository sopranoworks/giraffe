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
