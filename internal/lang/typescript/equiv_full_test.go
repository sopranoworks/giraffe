//go:build giraffe_full

package typescript

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/sopranoworks/giraffe/internal/lang/typescript/tsfull"
)

var update = flag.Bool("update", false, "rewrite testdata/equiv/full.golden.json from the full grammar")

// TestEquivalenceFull compares the derived grammar with the full grammar
// itself, built from ../grammar/regenerate.sh's output; with -update it
// records the full grammar's results as the golden file TestEquivalence
// reads.
func TestEquivalenceFull(t *testing.T) {
	full := extractSample(t, Grammar{TypeScript: tsfull.TypeScript(), TSX: tsfull.TSX()})
	if *update {
		b, err := json.MarshalIndent(full, "", "\t")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(equivDir, "full.golden.json"), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	compareSample(t, full, extractSample(t, Derived))
}
