package typescript

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// equivDir is the fixed sample of the equivalence test: its declarations and call sites under the derived grammar
// must equal the full grammar's, which full.golden.json records.
const equivDir = "testdata/equiv"

// sampleResult is what one file of the sample gives: every declaration
// and every call site, in the form compared.
type sampleResult struct {
	Path  string
	Decls []string
	Calls []string
}

// extractSample runs g over every TypeScript file of the sample.
func extractSample(t *testing.T, g Grammar) []sampleResult {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(equivDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && handles(p) {
			paths = append(paths, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	var out []sampleResult
	for _, p := range paths {
		content, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, equivDir+string(filepath.Separator)))
		es, cs := g.Extract(rel, "sample", content)
		r := sampleResult{Path: rel}
		for _, e := range es[1:] {
			r.Decls = append(r.Decls, renderDecl(e))
		}
		for _, c := range cs {
			r.Calls = append(r.Calls, renderCall(c))
		}
		out = append(out, r)
	}
	return out
}

func renderDecl(e entry.Entry) string {
	var pos []string
	for _, p := range e.Position {
		pos = append(pos, p.Name+"="+p.Value)
	}
	b, _ := json.Marshal([]any{e.Kind, e.Name, e.LineRange(), e.LineText, e.Scope, e.Exported, e.Test, strings.Join(pos, ";"), e.DocText})
	return string(b)
}

func renderCall(c entry.Call) string {
	b, _ := json.Marshal([]any{c.Line, c.Name, c.Via, c.In, c.Use, c.Test, c.Text})
	return string(b)
}

// TestEquivalence: the derived grammar gives the full grammar's
// declarations and call sites on the sample, as recorded.
func TestEquivalence(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(equivDir, "full.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden []sampleResult
	if err := json.Unmarshal(b, &golden); err != nil {
		t.Fatal(err)
	}
	compareSample(t, golden, extractSample(t, Derived))
}

func compareSample(t *testing.T, full, derived []sampleResult) {
	t.Helper()
	if len(full) != len(derived) {
		t.Fatalf("%d files in the full grammar's results, %d in the derived grammar's", len(full), len(derived))
	}
	decls, calls := 0, 0
	for i := range full {
		f, d := full[i], derived[i]
		if f.Path != d.Path {
			t.Fatalf("file %d: %s against %s", i, f.Path, d.Path)
		}
		decls += len(f.Decls)
		calls += len(f.Calls)
		if strings.Join(f.Decls, "\n") != strings.Join(d.Decls, "\n") {
			t.Errorf("%s: declarations differ:\nfull:\n%s\nderived:\n%s", f.Path, strings.Join(f.Decls, "\n"), strings.Join(d.Decls, "\n"))
		}
		if strings.Join(f.Calls, "\n") != strings.Join(d.Calls, "\n") {
			t.Errorf("%s: call sites differ", f.Path)
		}
	}
	if decls == 0 || calls == 0 {
		t.Fatalf("the sample gave %d declarations and %d call sites", decls, calls)
	}
}
