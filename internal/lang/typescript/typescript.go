// Package typescript extracts index entries from TypeScript source with
// tree-sitter, through cgo. The grammar underneath is
// giraffe's own, derived from tree-sitter-typescript (grammar/README.md):
// it follows current TypeScript where declarations occur and reads
// bodies, expressions and types only as balanced runs of tokens. The
// walk here is separate from the grammar, so the full grammar it was
// derived from runs through the same code (Grammar, Parse).
//
// It reads declarations — functions with their overload signatures,
// classes and their members, interfaces and theirs, type aliases, enums
// and their members, namespaces and `declare module`, top-level const,
// let and var — their extents, their doc comments (JSDoc or `//` lines
// immediately above) and, from the tokens, name-based call sites. A file
// with syntax errors keeps every declaration the parse still gives.
package typescript

import (
	"path"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/lang/typescript/tsgrammar"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// Extensions lists the file extensions this module claims: the only
// place they are named. ".d.ts" ends in ".ts".
var Extensions = []string{".ts", ".mts", ".cts", ".tsx"}

// langName is this module's value for an entry's Lang attribute.
const langName = "typescript"

// Grammar is a pair of tree-sitter languages, one per dialect: TSX for
// .tsx files, TypeScript for the rest.
type Grammar struct {
	TypeScript, TSX *sitter.Language
}

// Derived is giraffe's own grammar, the one Extract parses with.
var Derived = Grammar{TypeScript: tsgrammar.TypeScript(), TSX: tsgrammar.TSX()}

// Extract reports whether f is a TypeScript file and, if so, returns its
// own entry, one entry per declaration and its call sites. A file that
// does not parse cleanly is still handled: what the parse gives is kept,
// and nothing is reported as an error, since the entries are the
// diagnostic.
func Extract(f scanner.File, project string, assignments map[string]string) (entries []entry.Entry, calls []entry.Call, handled bool, err error) {
	if !handles(f.Path) {
		return nil, nil, false, nil
	}
	content, err := f.Content()
	if err != nil {
		return nil, nil, false, err
	}
	es, cs := Derived.Extract(f.Path, project, content)
	return es, cs, true, nil
}

// Extract parses content as the file at p with g and returns the file's
// entry, its declarations and its call sites.
func (g Grammar) Extract(p, project string, content []byte) ([]entry.Entry, []entry.Call) {
	t, _ := g.Parse(p, content)
	return extract(t, p, project, nil)
}

// Parse parses content as the file at p and mirrors the tree; errors is
// whether the tree has an ERROR or MISSING node.
func (g Grammar) Parse(p string, content []byte) (*tree, bool) {
	lang := g.TypeScript
	if strings.HasSuffix(p, ".tsx") {
		lang = g.TSX
	}
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(lang); err != nil {
		panic(err) // a grammar this package links is always loadable
	}
	st := parser.Parse(content, nil)
	defer st.Close()
	root := st.RootNode()
	return mirror(root, lang, content), root.HasError()
}

// extract walks t; record, when set, is told each declaration's node and
// the nodes read for it.
func extract(t *tree, p, project string, record func(*tree, int32, []int32)) ([]entry.Entry, []entry.Call) {
	test := isTestFile(p)
	w := &walker{
		t:       t,
		path:    p,
		project: project,
		test:    test,
		dts:     strings.HasSuffix(p, ".d.ts") || strings.HasSuffix(p, ".d.mts") || strings.HasSuffix(p, ".d.cts"),
		lines:   strings.Split(string(t.src), "\n"),
		base:    []entry.Position{{Name: "module", Value: path.Dir(p)}},
		record:  record,
	}
	file := entry.FileEntry(p, project, langName)
	file.Test = test
	w.run()
	for i := range w.out {
		w.out[i].Role = roleOf(w.out[i].Kind)
	}
	entries := append([]entry.Entry{file}, w.out...)
	return entries, w.callSites()
}

// isTestFile reports whether p is a test file by the conventions
// TypeScript projects name them with: *.test.ts(x), *.spec.ts(x),
// and anything under a __tests__ directory.
func isTestFile(p string) bool {
	base := path.Base(p)
	for _, kind := range []string{".test", ".spec"} {
		for _, e := range Extensions {
			if strings.HasSuffix(base, kind+e) {
				return true
			}
		}
	}
	return strings.HasPrefix(p, "__tests__/") || strings.Contains(p, "/__tests__/")
}

// handles reports whether p is one this module claims, by extension.
func handles(p string) bool {
	for _, e := range Extensions {
		if strings.HasSuffix(p, e) {
			return true
		}
	}
	return false
}

// roleOf is the role of a declaration of kind: a const, a let or a var
// is a value, a property and an enum's member are data reached through a
// qualifier, and a type alias, an enum, an interface, a namespace and a
// module are not called.
func roleOf(kind string) string {
	switch kind {
	case "const", "let", "var":
		return entry.RoleValue
	case "property", "member":
		return entry.RoleData
	case "type", "enum", "interface", "namespace", "module":
		return entry.RoleType
	}
	return entry.RoleCall
}
