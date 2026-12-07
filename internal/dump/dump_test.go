package dump

import (
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

func facts() ([]entry.Entry, []entry.Call) {
	es := []entry.Entry{
		{Path: "b.scala", Kind: "file", Name: "b", Lang: "scala", Size: 10, DeclCount: 1, Exported: true},
		{Path: "b.scala", Kind: "class", Name: "B", Lang: "scala", Line: 2, EndLine: 4, Scope: "public", Exported: true, Extends: []string{"A"}, Signature: "class B extends A", DocText: "one\ntwo"},
		{Path: "b.scala", Kind: "def", Name: "f", Owner: "B", Lang: "scala", Line: 3, EndLine: 3, Scope: "private[b]", Params: "(Int)", Position: []entry.Position{{Name: "package", Value: "p"}, {Name: "class", Value: "B"}}},
		{Path: "a.go", Kind: "file", Name: "a", Lang: "go"},
		{Path: "a.go", Kind: "method", Name: "M", Lang: "go", Line: 5, Position: []entry.Position{{Name: "module", Value: "."}, {Name: "receiver", Value: "T"}}},
	}
	cs := []entry.Call{{Path: "b.scala", Name: "g", Line: 3, Via: "x", In: "B.f", Text: "x.g(1)"}, {Path: "b.scala", Name: "h", Line: 3, Use: true, In: "B.f"}}
	return es, cs
}

// A header naming the columns, one line per fact in
// an order that depends on the facts alone, the same columns for every
// language, line breaks kept on their line.
func TestWrite(t *testing.T) {
	es, cs := facts()
	var a, b strings.Builder
	if _, err := Write(&a, es, cs, nil, Filter{}, Tree{}); err != nil {
		t.Fatal(err)
	}
	rev := append([]entry.Entry(nil), es...)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	sb, _ := Write(&b, rev, []entry.Call{cs[1], cs[0]}, nil, Filter{}, Tree{})
	n := sb.Lines
	if a.String() != b.String() {
		t.Errorf("order depends on the input's:\n%s\n%s", a.String(), b.String())
	}
	lines := strings.Split(strings.TrimSuffix(a.String(), "\n"), "\n")
	if lines[0] != strings.TrimSuffix(Header, "\n") || len(lines) != n+1 {
		t.Fatalf("header or count: %q, %d lines for %d facts", lines[0], len(lines), n)
	}
	var facts []string
	for _, l := range lines[1:] {
		f := strings.Split(l, "\t")
		if len(f) != len(Columns) {
			t.Errorf("%d columns, want %d: %q", len(f), len(Columns), l)
		}
		facts = append(facts, f[0]+":"+f[7])
	}
	if got := strings.Join(facts, " "); got != "file:a decl:M file:b decl:B impl:A decl:f call:g use:h" {
		t.Errorf("facts in order: %s", got)
	}
	if !strings.Contains(a.String(), "\tB\tf\tprivate[b]\t0\t(Int)\t") || !strings.Contains(a.String(), "one\\ntwo") {
		t.Errorf("columns:\n%s", a.String())
	}
	var c strings.Builder
	if s, _ := Write(&c, es, cs, nil, Filter{Lang: "scala", Kind: "def"}, Tree{}); s.Lines != 1 {
		n := s.Lines
		t.Errorf("filter kept %d lines:\n%s", n, c.String())
	}
}

// Every file of the tree is a file line, its read
// column saying whether it was parsed and, if not, why; the summary
// counts the unparsed files by extension, most first, under the path
// filter alone.
func TestWrite_FilesNotRead(t *testing.T) {
	es := []entry.Entry{
		{Path: "a/x.go", Kind: "file", Name: "x", Lang: "go", Exported: true},
		{Path: "a/x.go", Kind: "func", Name: "F", Lang: "go", Line: 1, Exported: true},
		{Path: "a/n.md", Kind: "file", Name: "n", Exported: true},
		{Path: "a/m.md", Kind: "file", Name: "m", Exported: true},
		{Path: "a/k.proto", Kind: "file", Name: "k", Exported: true},
		{Path: "a/odd.foo", Kind: "file", Name: "odd", Lang: "foo", Exported: true}, // an operator's label, no parser
	}
	tree := Tree{Parsers: map[string]bool{"go": true}, Files: []TreeFile{
		{Path: "a/x.go", Size: 9}, {Path: "a/n.md"}, {Path: "a/m.md"}, {Path: "a/k.proto"}, {Path: "a/odd.foo"},
		{Path: "examples/e.go", Size: 5, Why: ReadExcluded},
		{Path: "a/tool", Size: 7, Why: ReadBinary},
		{Path: "vendored", Why: ReadSubmodule},
		{Path: "a/l", Why: ReadLink},
	}}
	var b strings.Builder
	sum, err := Write(&b, es, nil, nil, Filter{}, tree)
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]string{}
	for _, l := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")[1:] {
		f := strings.Split(l, "\t")
		if len(f) != len(Columns) {
			t.Fatalf("%d columns, want %d: %q", len(f), len(Columns), l)
		}
		if f[0] == "file" {
			read[f[1]] = f[4] + "/" + f[20]
		} else if f[20] != "" {
			t.Errorf("read column set on a %s line: %q", f[0], l)
		}
	}
	want := map[string]string{"a/x.go": "go/parsed", "a/n.md": "/unparsed", "a/m.md": "/unparsed", "a/k.proto": "/unparsed",
		"a/odd.foo": "foo/unparsed", "examples/e.go": "/excluded", "a/tool": "/binary", "vendored": "/submodule", "a/l": "/link"}
	for p, w := range want {
		if read[p] != w {
			t.Errorf("%s: lang/read %q, want %q", p, read[p], w)
		}
	}
	if len(read) != len(want) {
		t.Errorf("file lines %v", read)
	}
	if got, w := sum.NotParsedLine(), "not parsed: 2 .md, 1 .foo, 1 .proto, 1 submodule\texcluded: 3 (2 by a path rule, 1 binary)"; got != w {
		t.Errorf("summary %q, want %q", got, w)
	}
	// --lang drops the unparsed lines but not their count; --path narrows both.
	var c strings.Builder
	sum, _ = Write(&c, es, nil, nil, Filter{Lang: "go"}, tree)
	if strings.Contains(c.String(), "n.md") || sum.NotParsed[".md"] != 2 {
		t.Errorf("--lang go: %v\n%s", sum.NotParsed, c.String())
	}
	sum, _ = Write(&c, es, nil, nil, Filter{Path: "examples/"}, tree)
	if got := sum.NotParsedLine(); got != "not parsed: none\texcluded: 1" {
		t.Errorf("--path examples/: %q", got)
	}
}

// Typed and body are columns 22 and 23 of a decl
// line, every line has every column, and the read column stays where it
// was.
func TestWrite_TypedAndBody(t *testing.T) {
	es := []entry.Entry{
		{Path: "a.scala", Kind: "file", Name: "a", Lang: "scala"},
		{Path: "a.scala", Kind: "val", Name: "x", Lang: "scala", Line: 2, Typed: entry.TypeUnwritten, Body: "0123456789ab"},
		{Path: "a.scala", Kind: "class", Name: "C", Lang: "scala", Line: 3, Extends: []string{"B"}},
	}
	cs := []entry.Call{{Path: "a.scala", Name: "g", Line: 2}}
	var b strings.Builder
	if _, err := Write(&b, es, cs, nil, Filter{}, Tree{Parsers: map[string]bool{"scala": true}}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if h := strings.Split(strings.TrimPrefix(lines[0], "# "), "\t"); len(h) != 24 || h[20] != "read" || h[21] != "typed" || h[22] != "body" {
		t.Fatalf("header %q", lines[0])
	}
	for _, l := range lines[1:] {
		c := strings.Split(l, "\t")
		if len(c) != 24 {
			t.Errorf("%d columns: %q", len(c), l)
			continue
		}
		switch {
		case c[0] == "decl" && c[7] == "x":
			if c[21] != "unwritten" || c[22] != "0123456789ab" {
				t.Errorf("x: %q", l)
			}
		case c[0] == "file":
			if c[20] != "parsed" || c[21] != "" || c[22] != "" {
				t.Errorf("file: %q", l)
			}
		}
	}
}

// A parsed file with no declaration says 0, and a call or
// a use carries its file's project.
func TestWrite_DeclsZeroAndProject(t *testing.T) {
	es := []entry.Entry{
		{Path: "a.go", Kind: "file", Name: "a", Lang: "go", Project: "p"},
		{Path: "b.go", Kind: "file", Name: "b", Lang: "go", Project: "p", DeclCount: 1},
		{Path: "b.go", Kind: "func", Name: "F", Lang: "go", Line: 1, Project: "p"},
	}
	cs := []entry.Call{{Path: "b.go", Name: "g", Line: 1}, {Path: "b.go", Name: "h", Line: 1, Use: true}}
	var b strings.Builder
	if _, err := Write(&b, es, cs, nil, Filter{}, Tree{Parsers: map[string]bool{"go": true}}); err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")[1:] {
		c := strings.Split(l, "\t")
		switch {
		case c[0] == "file" && c[1] == "a.go" && c[17] != "0":
			t.Errorf("a.go decls %q, want 0", c[17])
		case (c[0] == "call" || c[0] == "use") && c[14] != "p":
			t.Errorf("%s project %q, want p", c[0], c[14])
		}
	}
}

// A file line giraffe did not read — excluded, binary, a
// submodule — still carries its project and test.
func TestWrite_UnreadFileProject(t *testing.T) {
	es := []entry.Entry{{Path: "a.go", Kind: "file", Name: "a", Lang: "go", Project: "p"}}
	tree := Tree{Parsers: map[string]bool{"go": true},
		Files:   []TreeFile{{Path: "a.go"}, {Path: "lib/x.jar", Why: ReadBinary}, {Path: "sub", Why: ReadSubmodule}},
		Project: func(string) string { return "p" }}
	var b strings.Builder
	if _, err := Write(&b, es, nil, nil, Filter{}, tree); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")[1:] {
		c := strings.Split(l, "\t")
		if c[0] == "file" && (c[1] == "lib/x.jar" || c[1] == "sub") {
			n++
			if c[13] != "0" || c[14] != "p" {
				t.Errorf("%s: test %q project %q", c[1], c[13], c[14])
			}
		}
	}
	if n != 2 {
		t.Errorf("%d unread file lines", n)
	}
}
