package tsgrammar

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGeneratedFilesAreTheScriptsOutput checks every file regenerate.sh
// writes here against the sha256 the script recorded beside its layers
// (../grammar/generated.sha256), so a file edited by hand, or left
// behind by a regeneration that did not finish, fails. Go's build cache
// sees these files, since they sit in the package directory.
func TestGeneratedFilesAreTheScriptsOutput(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "grammar", "generated.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		want, name, ok := strings.Cut(sc.Text(), "  ")
		if !ok {
			t.Fatalf("malformed line %q", sc.Text())
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s: sha256 %s, generated.sha256 says %s", name, got, want)
		}
		n++
	}
	if n == 0 {
		t.Fatal("generated.sha256 lists no files")
	}
}

// TestRegenerationReproducesTheCommittedGrammar runs regenerate.sh
// --check, which regenerates from the three layers and compares with
// what is committed. It fetches the pinned packages and CLI, so it runs
// only when GIRAFFE_GRAMMAR_CHECK=1.
func TestRegenerationReproducesTheCommittedGrammar(t *testing.T) {
	if os.Getenv("GIRAFFE_GRAMMAR_CHECK") != "1" {
		t.Skip("set GIRAFFE_GRAMMAR_CHECK=1 to regenerate from the layers (needs network, go, curl, git)")
	}
	cmd := exec.Command("./regenerate.sh", "--check")
	cmd.Dir = filepath.Join("..", "grammar")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("regenerate.sh --check: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
