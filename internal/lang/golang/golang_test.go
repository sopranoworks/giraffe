package golang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

const src = `// Package sample is a fixture for the extractor's own tests.
package sample

import "sync"

// Retry retries with backoff.
func Retry() error { return nil }

func unexported() {}

// Config holds retry settings.
type Config struct {
	// Name is the config's own label.
	Name string
	max  int // unexported, no doc

	sync.Mutex // embedded, named after its own type

	_ int // blank: never addressable
}

// Do runs the configured retry.
func (c Config) Do() {}

func (c *Config) reset() {}

const (
	// Attempts is the retry ceiling.
	Attempts = 3
	backoff  = 2 // unexported, no doc
)

type (
	// Policy groups retry knobs.
	Policy struct{}
	hidden  struct{}
)

var Enabled = true

// Run runs one attempt.
func Run() error {
	return Retry()
}

// Limits bound retries.
var (
	MaxWait = 10
)
`

func TestExtract(t *testing.T) {
	f := scanner.WithContent("internal/retry/retry.go", []byte(src))
	entries, _, handled, err := Extract(f, "giraffe", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !handled {
		t.Fatal("expected Extract to handle a .go file")
	}

	got := make(map[string]entry.Entry)
	for _, e := range entries {
		got[e.Name] = e
	}

	// The file's own entry always comes back alongside its
	// declarations now — not computed separately by
	// index.Refresh.
	if fe, ok := got["retry"]; !ok || fe.Kind != entry.KindFile {
		t.Errorf("expected a file entry named %q, got %v", "retry", got["retry"])
	} else if fe.Lang != "go" || fe.Ext != "go" {
		t.Errorf("file entry Lang/Ext = %q/%q, want go/go", fe.Lang, fe.Ext)
	}

	want := map[string]struct {
		kind     string
		doc      string
		scope    string
		exported bool
	}{
		"Retry":      {"func", "Retry retries with backoff.", scopeExported, true},
		"unexported": {"func", "", scopePackage, false},
		"Config":     {"type", "Config holds retry settings.", scopeExported, true},
		"Attempts":   {"const", "Attempts is the retry ceiling.", scopeExported, true},
		"backoff":    {"const", "", scopePackage, false},
		"Policy":     {"type", "Policy groups retry knobs.", scopeExported, true},
		"hidden":     {"type", "", scopePackage, false},
		"Enabled":    {"var", "", scopeExported, true},
	}
	for name, w := range want {
		e, ok := got[name]
		if !ok {
			t.Errorf("expected %s in extracted entries, got %v", name, names(entries))
			continue
		}
		if e.Kind != w.kind {
			t.Errorf("%s: kind = %q, want %q", name, e.Kind, w.kind)
		}
		if e.Doc != w.doc {
			t.Errorf("%s: doc = %q, want %q", name, e.Doc, w.doc)
		}
		if e.Scope != w.scope {
			t.Errorf("%s: scope = %q, want %q", name, e.Scope, w.scope)
		}
		if e.Exported != w.exported {
			t.Errorf("%s: exported = %v, want %v", name, e.Exported, w.exported)
		}
		if e.Ext != "go" || e.Lang != "go" {
			t.Errorf("%s: Ext/Lang = %q/%q, want go/go", name, e.Ext, e.Lang)
		}
		if e.Line == 0 || e.LineText == "" {
			t.Errorf("%s: Line/LineText = %d/%q, want both set", name, e.Line, e.LineText)
		}
		if e.Path != "internal/retry/retry.go" {
			t.Errorf("%s: path = %q", name, e.Path)
		}
		if len(e.Position) != 1 || e.Position[0].Name != "module" || e.Position[0].Value != "internal/retry" {
			t.Errorf("%s: position = %v, want module:internal/retry", name, e.Position)
		}
	}

	// Methods and fields carry a second Position pair — their
	// receiver or containing type — after the shared module position;
	// their Name is their own bare name, never qualified by the type.
	wantSecond := map[string]struct {
		kind         string
		doc          string
		exported     bool
		positionName string
		positionVal  string
	}{
		"Do":    {"method", "Do runs the configured retry.", true, "receiver", "Config"},
		"reset": {"method", "", false, "receiver", "Config"},
		"Name":  {"field", "Name is the config's own label.", true, "type", "Config"},
		"max":   {"field", "", false, "type", "Config"},
		"Mutex": {"field", "", true, "type", "Config"}, // embedded, named after sync.Mutex
	}
	for name, w := range wantSecond {
		e, ok := got[name]
		if !ok {
			t.Errorf("expected %s in extracted entries, got %v", name, names(entries))
			continue
		}
		if e.Kind != w.kind {
			t.Errorf("%s: kind = %q, want %q", name, e.Kind, w.kind)
		}
		if e.Doc != w.doc {
			t.Errorf("%s: doc = %q, want %q", name, e.Doc, w.doc)
		}
		if e.Exported != w.exported {
			t.Errorf("%s: exported = %v, want %v", name, e.Exported, w.exported)
		}
		if len(e.Position) != 2 || e.Position[0].Name != "module" || e.Position[1].Name != w.positionName || e.Position[1].Value != w.positionVal {
			t.Errorf("%s: position = %v, want module:internal/retry then %s:%s", name, e.Position, w.positionName, w.positionVal)
		}
		if e.Line == 0 || e.LineText == "" {
			t.Errorf("%s: Line/LineText = %d/%q, want both set", name, e.Line, e.LineText)
		}
	}

	if _, present := got["_"]; present {
		t.Error("a blank field (_) should never be extracted: it is not addressable")
	}
}

// TestExtract_RangeIsTheDeclarationsOwnExtent: every kind carries
// the line it ends on — a func through its
// closing brace, a struct type through its closing brace, a spec inside
// a group its own line only, a field its own line, a one-liner the same
// line it starts on — and the range starts at the doc comment directly
// above the declaration when there is one. A group's comment is not
// directly above any one of its specs and does not widen them, though
// its text is still what they show. LineText stays the declaration's
// own line, not the doc's. The expected numbers are src's own line
// numbers, counted from its first line (the "// Package sample"
// comment), not this file's.
func TestExtract_RangeIsTheDeclarationsOwnExtent(t *testing.T) {
	f := scanner.WithContent("internal/retry/retry.go", []byte(src))
	entries, _, _, err := Extract(f, "giraffe", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]entry.Entry)
	for _, e := range entries {
		got[e.Name] = e
	}
	want := map[string]struct {
		line, end int
		text      string
	}{
		"Retry":    {6, 7, "func Retry() error { return nil }"},                  // func on one line, its doc above
		"Run":      {41, 44, "func Run() error {"},                               // func, doc through closing brace
		"Config":   {11, 20, "type Config struct {"},                             // ungrouped type: the keyword's doc is its own
		"Name":     {13, 14, "Name string"},                                      // field with a doc
		"Mutex":    {17, 17, "sync.Mutex // embedded, named after its own type"}, // embedded field; a trailing comment is not a doc
		"Do":       {22, 23, "func (c Config) Do() {}"},                          // method, one line, doc above
		"Attempts": {28, 29, "Attempts = 3"},                                     // spec in a const group: its own doc and line, not the group's 27-31
		"Policy":   {34, 35, "Policy struct{}"},                                  // spec in a type group
		"Enabled":  {39, 39, "var Enabled = true"},                               // var, no doc
		"MaxWait":  {48, 48, "MaxWait = 10"},                                     // grouped spec with no doc of its own: the group's (46) does not widen it
	}
	for name, w := range want {
		e, ok := got[name]
		if !ok {
			t.Errorf("expected %s in extracted entries, got %v", name, names(entries))
			continue
		}
		if e.Line != w.line || e.EndLine != w.end {
			t.Errorf("%s: Line-EndLine = %d-%d, want %d-%d", name, e.Line, e.EndLine, w.line, w.end)
		}
		if e.LineText != w.text {
			t.Errorf("%s: LineText = %q, want %q", name, e.LineText, w.text)
		}
	}
	if d := got["MaxWait"].Doc; d != "Limits bound retries." {
		t.Errorf("MaxWait: doc = %q, want the group's comment lent as text even though it is outside the range", d)
	}
	if fe := got["retry"]; fe.Line != 0 || fe.EndLine != 0 {
		t.Errorf("file entry: Line/EndLine = %d/%d, want 0/0 (a file addresses no line)", fe.Line, fe.EndLine)
	}
}

// TestExtract_DeclinesAWrongExtension: this module
// checks its own extension, and no other file reaches it.
func TestExtract_DeclinesAWrongExtension(t *testing.T) {
	f := scanner.WithContent("README.md", []byte("# hello\n"))
	entries, _, handled, err := Extract(f, "giraffe", nil)
	if handled || entries != nil || err != nil {
		t.Errorf("Extract(.md) = %v, %v, %v, want nil, false, nil", entries, handled, err)
	}
}

// TestExtract_DeclinesUnparseableContent: the
// extension matched, the content did not — the same "not handled"
// answer as a wrong extension, with the parse failure attached as a
// diagnostic rather than silently dropped.
func TestExtract_DeclinesUnparseableContent(t *testing.T) {
	f := scanner.WithContent("broken.go", []byte("not valid go {{{"))
	entries, _, handled, err := Extract(f, "giraffe", nil)
	if handled || entries != nil {
		t.Errorf("Extract(unparseable .go) = %v, %v, want nil, false", entries, handled)
	}
	if err == nil {
		t.Error("expected a parse-error diagnostic, got nil")
	}
}

// TestExtract_DeclinesUnreadableContent: a .go path
// whose content cannot actually be read — scanner.Open's read is
// lazy, so this only surfaces once Extract calls f.Content() — is
// declined the same way unparseable content is: not handled, with the
// read failure attached as a diagnostic.
func TestExtract_DeclinesUnreadableContent(t *testing.T) {
	f := scanner.Open(t.TempDir(), scanner.FileMeta{Path: "does-not-exist.go"})
	entries, _, handled, err := Extract(f, "giraffe", nil)
	if handled || entries != nil {
		t.Errorf("Extract(unreadable .go) = %v, %v, want nil, false", entries, handled)
	}
	if err == nil {
		t.Error("expected a read-error diagnostic, got nil")
	}
}

func names(entries []entry.Entry) []string {
	var ns []string
	for _, e := range entries {
		ns = append(ns, e.Name)
	}
	return ns
}

// TestExtract_TestFileMarksEveryEntry: a "_test.go"
// file is handled exactly like any other Go file — its declarations
// are extracted the same way — with Test true on every one of them,
// the file entry included; a non-test file's entries carry Test false.
func TestExtract_TestFileMarksEveryEntry(t *testing.T) {
	const src = "package sample\n\nimport \"testing\"\n\n// TestHelper exercises Helper.\nfunc TestHelper(t *testing.T) {}\n\ntype fixture struct{ n int }\n"
	for _, c := range []struct {
		path string
		want bool
	}{{"pkg/thing_test.go", true}, {"pkg/thing.go", false}} {
		entries, _, handled, err := Extract(scanner.WithContent(c.path, []byte(src)), "giraffe", nil)
		if err != nil || !handled || len(entries) < 3 {
			t.Fatalf("%s: handled=%v err=%v entries=%d", c.path, handled, err, len(entries))
		}
		for _, e := range entries {
			if e.Test != c.want {
				t.Errorf("%s: entry %s (%s): Test = %v, want %v", c.path, e.Name, e.Kind, e.Test, c.want)
			}
		}
	}
}

// TestCallSites: every call expression yields one Call
// per distinct (name, line) — a bare call, a selector's selected name
// with the qualifier it hangs off, a chain's last name, a call's own
// result as qualifier, a generic instantiation looked through — and a
// predeclared identifier (make, len, string(x)) is not a call site of
// anything the index holds.
func TestCallSites(t *testing.T) {
	const calls = `package sample

type M struct{ tallies *N }
type N struct{}

func (n *N) Totalize(a int) int { return a }
func (m *M) Tallies() *N        { return m.tallies }
func helper() {}

func Run(m *M, xs []int) int {
	helper()
	n := len(xs)
	s := make([]int, 0, n)
	_ = string(rune(n))
	_ = m.tallies.Totalize(1) + m.Tallies().Totalize(2)
	_ = (m.Tallies()).Totalize(3)
	_ = Gen[int](4)
	_ = pkg.Other(5); helper()
	return len(s)
}

func Gen[T any](v T) T { return v }
`
	f := scanner.WithContent("internal/retry/calls.go", []byte(calls))
	_, got, handled, err := Extract(f, "giraffe", nil)
	if err != nil || !handled {
		t.Fatalf("Extract: handled=%v err=%v", handled, err)
	}
	want := []entry.Call{
		{Path: "internal/retry/calls.go", Name: "tallies", Line: 7, Via: "m", Text: "func (m *M) Tallies() *N        { return m.tallies }", In: "M.Tallies", Use: true, Self: true}, // a field read is a use, through the method's own receiver
		{Path: "internal/retry/calls.go", Name: "helper", Line: 11, Text: "helper()", In: "Run"},
		{Path: "internal/retry/calls.go", Name: "Tallies", Line: 15, Via: "m", Text: "_ = m.tallies.Totalize(1) + m.Tallies().Totalize(2)", In: "Run"}, // line, then name: Tallies before Totalize
		{Path: "internal/retry/calls.go", Name: "Totalize", Line: 15, Via: "tallies", Text: "_ = m.tallies.Totalize(1) + m.Tallies().Totalize(2)", In: "Run"},
		{Path: "internal/retry/calls.go", Name: "tallies", Line: 15, Via: "m", Text: "_ = m.tallies.Totalize(1) + m.Tallies().Totalize(2)", In: "Run", Use: true}, // m.tallies is selected, not called
		{Path: "internal/retry/calls.go", Name: "Tallies", Line: 16, Via: "m", Text: "_ = (m.Tallies()).Totalize(3)", In: "Run"},
		{Path: "internal/retry/calls.go", Name: "Totalize", Line: 16, Via: "Tallies", Text: "_ = (m.Tallies()).Totalize(3)", In: "Run"},
		{Path: "internal/retry/calls.go", Name: "Gen", Line: 17, Text: "_ = Gen[int](4)", In: "Run"},
		{Path: "internal/retry/calls.go", Name: "Other", Line: 18, Via: "pkg", Text: "_ = pkg.Other(5); helper()", In: "Run"},
		{Path: "internal/retry/calls.go", Name: "helper", Line: 18, Text: "_ = pkg.Other(5); helper()", In: "Run"},
	}
	if len(got) != len(want) {
		t.Fatalf("callSites = %+v\nwant %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// Line 15's two Totalize calls, via tallies and via Tallies(), are
	// one site: the line is the place, and the first qualifier seen
	// stands (see callSites).
	_, none, handled, err := Extract(scanner.WithContent("README.md", []byte("# x")), "giraffe", nil)
	if handled || err != nil || none != nil {
		t.Errorf("a file this module declines yields no calls: %v %v %v", none, handled, err)
	}
}

// TestCallSites_UsesOfAField: a selected name that is
// not called — a field set, its address taken, read through a call's
// result — is a use, Use true, with the same line, qualifier and
// enclosing declaration a call carries; the selector a call calls is
// the call's site and not a use of its own; a package-qualified name
// referred to without a call is a use too.
func TestCallSites_UsesOfAField(t *testing.T) {
	const src = `package tail

type TailOptions struct{ Header bool }

func (o *TailOptions) AddFlags(cmd *Cmd) {
	cmd.Flags().BoolVar(&o.Header, "header", o.Header, "header each line")
	o.Header = true
	_ = pkg.Name
	o.write()
}
`
	f := scanner.WithContent("cmd/tail/tail.go", []byte(src))
	_, got, _, err := Extract(f, "tailctl", nil)
	if err != nil {
		t.Fatal(err)
	}
	var uses, calls []string
	for _, c := range got {
		if c.Use {
			uses = append(uses, fmt.Sprintf("%s:%d via %s in %s", c.Name, c.Line, c.Via, c.In))
		} else {
			calls = append(calls, fmt.Sprintf("%s:%d", c.Name, c.Line))
		}
	}
	wantUses := []string{"Header:6 via o in TailOptions.AddFlags", "Header:7 via o in TailOptions.AddFlags", "Name:8 via pkg in TailOptions.AddFlags"}
	wantCalls := []string{"BoolVar:6", "Flags:6", "write:9"}
	if strings.Join(uses, "|") != strings.Join(wantUses, "|") {
		t.Errorf("uses = %q, want %q", uses, wantUses)
	}
	if strings.Join(calls, "|") != strings.Join(wantCalls, "|") {
		t.Errorf("calls = %q, want %q", calls, wantCalls)
	}
}

// TestCallSites_BareNamesOfAPackage: a package's own
// constant or variable referred to by its bare name is a use, in a
// body and in a package-level initialiser; a name in a declaring, type
// or key position is not, nor is a name the file's functions declare.
func TestCallSites_BareNamesOfAPackage(t *testing.T) {
	const src = `package walk

const maxWalk = 100

var limit = maxWalk * 2

type Status string

const StatusOpen Status = "open"

type R struct{ S Status }

func step(n int, xs []string) R {
	for _, x := range xs {
		_ = x
	}
	if n >= maxWalk {
		return R{S: StatusOpen}
	}
	var local = limit
	_ = local
	return R{}
}
`
	_, got, _, err := Extract(scanner.WithContent("pkg/walk/walk.go", []byte(src)), "w", nil)
	if err != nil {
		t.Fatal(err)
	}
	var uses []string
	for _, c := range got {
		if c.Use {
			uses = append(uses, fmt.Sprintf("%s:%d in %s", c.Name, c.Line, c.In))
		}
	}
	want := []string{"maxWalk:5 in ", "maxWalk:17 in step", "StatusOpen:18 in step", "limit:20 in step"}
	if strings.Join(uses, "|") != strings.Join(want, "|") {
		t.Errorf("uses = %q, want %q", uses, want)
	}
}

// TestExtract_TestFileMarksEveryEntryAndCallSite: a
// "_test.go" file is handled exactly like any other Go file — its own
// entry, its declarations and its call sites all extracted — with
// Test true on every one of them; a non-test file's entries carry
// Test false. This is what lets a caller tell a test's declarations
// and call sites apart from production code's, now that the scanner no
// longer excludes "_test.go" by name.
func TestExtract_TestFileMarksEveryEntryAndCallSite(t *testing.T) {
	const testSrc = `package sample

func helper() {}

func TestHelper(t *T) {
	helper()
}
`
	entries, calls, handled, err := Extract(scanner.WithContent("pkg/thing_test.go", []byte(testSrc)), "giraffe", nil)
	if err != nil || !handled {
		t.Fatalf("Extract: handled=%v err=%v", handled, err)
	}
	if len(entries) == 0 || len(calls) == 0 {
		t.Fatalf("expected declarations and call sites, got %d entries and %d calls", len(entries), len(calls))
	}
	for _, e := range entries {
		if !e.Test {
			t.Errorf("entry %s (%s): Test = false, want true", e.Name, e.Kind)
		}
	}

	prodEntries, _, handled, err := Extract(scanner.WithContent("pkg/thing.go", []byte("package sample\n\nfunc helper() {}\n")), "giraffe", nil)
	if err != nil || !handled {
		t.Fatalf("Extract: handled=%v err=%v", handled, err)
	}
	for _, e := range prodEntries {
		if e.Test {
			t.Errorf("entry %s (%s): Test = true, want false", e.Name, e.Kind)
		}
	}
}

// TestExtract_SyntaxErrorKeepsTheRest: a syntax error
// does not drop the file. What go/parser's partial AST still holds —
// the declarations before the error, the one it is in, and those its
// recovery reaches after it — is kept, the file is handled, and the
// error comes back as a diagnostic.
func TestExtract_SyntaxErrorKeepsTheRest(t *testing.T) {
	for _, c := range []struct {
		src  string
		want []string
	}{
		{"package p\n\n// Before is fine.\nfunc Before() {}\n\nfunc Broken() {\n\tx := := 1\n}\n", []string{"func Before", "func Broken"}},
		{"package p\n\nfunc Before() {}\n\nvar x = = 1\n\ntype T struct{ F int }\n", []string{"func Before", "var x", "type T", "field F"}},
	} {
		entries, _, handled, err := Extract(scanner.WithContent("p/broken.go", []byte(c.src)), "giraffe", nil)
		if !handled {
			t.Fatalf("handled = false, want true: a syntax error must not drop the file")
		}
		if err == nil {
			t.Error("want the syntax error as a diagnostic")
		}
		got := map[string]bool{}
		for _, e := range entries[1:] {
			got[e.Kind+" "+e.Name] = true
		}
		for _, w := range c.want {
			if !got[w] {
				t.Errorf("missing %q among %v", w, got)
			}
		}
	}
}

func extractGo(t *testing.T, src string) []entry.Entry {
	t.Helper()
	es, _, _, err := Extract(scanner.WithContent("a.go", []byte(src)), "p", nil)
	if err != nil {
		t.Fatal(err)
	}
	return es[1:]
}

// A var or a const without a type is unwritten, every
// other kind that has a type is written, a type is ""; Body is set when
// there is a body or a value.
func TestTyped(t *testing.T) {
	src := `package a
var VW int = 1
var VU = 1
var VD int
const CW int64 = 10
const CU = 10
const (
	GW int = iota
	GR
	GU = iota
	GS
)
func F() {}
func FR() (int, error) { return 0, nil }
func Asm(x int) int
type T struct{ X int }
func (T) M() int { return 1 }
`
	want := map[string][2]string{
		"VW": {entry.TypeWritten, "x"}, "VU": {entry.TypeUnwritten, "x"}, "VD": {entry.TypeWritten, ""},
		"CW": {entry.TypeWritten, "x"}, "CU": {entry.TypeUnwritten, "x"},
		"GW": {entry.TypeWritten, "x"}, "GR": {entry.TypeWritten, "x"}, "GU": {entry.TypeUnwritten, "x"}, "GS": {entry.TypeUnwritten, "x"},
		"F": {entry.TypeWritten, "x"}, "FR": {entry.TypeWritten, "x"}, "Asm": {entry.TypeWritten, ""},
		"T": {"", "x"}, "X": {entry.TypeWritten, ""}, "M": {entry.TypeWritten, "x"},
	}
	for _, e := range extractGo(t, src) {
		w, ok := want[e.Name]
		if !ok {
			t.Errorf("unexpected %s", e.Name)
			continue
		}
		delete(want, e.Name)
		if e.Typed != w[0] || (e.Body != "") != (w[1] != "") {
			t.Errorf("%s %s: typed %q body %q, want %q and body %v", e.Kind, e.Name, e.Typed, e.Body, w[0], w[1] != "")
		}
	}
	for n := range want {
		t.Errorf("%s: not extracted", n)
	}
}

// Body does not change with layout or comments, and changes with a
// token.
func TestBody_Tokens(t *testing.T) {
	body := func(src string) string {
		return extractGo(t, "package a\n"+src)[0].Body
	}
	a := body("func F(x int) int { return x + 1 } // one\n")
	b := body("func F(x int) int {\n\t// c\n\treturn x +\n\t\t1\n}\n")
	c := body("func F(x int) int { return x + 2 }\n")
	if a == "" || a != b {
		t.Errorf("layout and comments changed the body: %q, %q", a, b)
	}
	if a == c {
		t.Errorf("a token change kept the body: %q", a)
	}
	v1, v2, v3 := body("var V = 10\n"), body("var V = /* ten */ 10 // x\n"), body("var V = 10.0\n")
	if v1 == "" || v1 != v2 || v1 == v3 {
		t.Errorf("var V: %q %q %q", v1, v2, v3)
	}
}

// Signature and Params for every Go kind that has a type
// or a parameter list, the same whatever the layout.
func TestSignature(t *testing.T) {
	src := `package a

// F does.
func F[T any](a, b int, c ...string) (int, error) { return 0, nil }
func (r *Recv[K]) M(ch chan<- int, m map[string][]*T) <-chan int { return nil }
type S struct { // c
	A, B int ` + "`json:\"a\"`" + `
	*Emb
}
type I interface{ M() error; ~int | string }
type Al = map[string]int
type N []byte
var V, W int = 1, 2
var X = 3
const (
	G Kind = iota
	H
)
`
	want := map[string][2]string{
		"F":   {"func F[T any](a, b int, c ...string) (int, error)", "(int,int,...string)"},
		"M":   {"func (r *Recv[K]) M(ch chan<- int, m map[string][]*T) <-chan int", "(chan<-int,map[string][]*T)"},
		"S":   {"type S struct", ""},
		"A":   {"A, B int `json:\"a\"`", ""},
		"Emb": {"*Emb", ""},
		"I":   {"type I interface{ M() error; ~int | string }", ""},
		"Al":  {"type Al = map[string]int", ""},
		"N":   {"type N []byte", ""},
		"V":   {"var V, W int", ""},
		"X":   {"var X", ""},
		"G":   {"const G Kind", ""},
		"H":   {"const H Kind", ""},
	}
	for _, e := range extractGo(t, src) {
		w, ok := want[e.Name]
		if !ok {
			continue
		}
		delete(want, e.Name)
		if e.Signature != w[0] || e.Params != w[1] {
			t.Errorf("%s: signature %q params %q, want %q %q", e.Name, e.Signature, e.Params, w[0], w[1])
		}
	}
	for n := range want {
		t.Errorf("%s: not extracted", n)
	}
	// the same declarations laid out otherwise, with comments
	other := `package a
func F[T any](
	a, b int, // x
	c ...string,
) (int,
	error) {
	return 0, nil
}
type I interface {
	M() error /* y */
	~int | string
}
`
	for _, e := range extractGo(t, other) {
		switch e.Name {
		case "F":
			if e.Signature != "func F[T any](a, b int, c ...string) (int, error)" || e.Params != "(int,int,...string)" {
				t.Errorf("F laid out: %q %q", e.Signature, e.Params)
			}
		case "I":
			if e.Signature != "type I interface{ M() error; ~int | string }" {
				t.Errorf("I laid out: %q", e.Signature)
			}
		}
	}
	// a change of the result type changes the signature
	if e := extractGo(t, "package a\nfunc F() int64 { return 0 }\n")[0]; e.Signature != "func F() int64" {
		t.Errorf("F() int64: %q", e.Signature)
	}
}
