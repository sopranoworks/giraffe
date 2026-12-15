// Package scala extracts index entries from Scala source with
// tree-sitter, through cgo, using the upstream tree-sitter-scala
// grammar (MIT; the version is pinned in go.mod).
//
// It reads every declaration at top level, in a package body and in a
// type's body — class, trait, object, enum and its cases, def (each
// overload its own entry), val, var, type and given — the val and var
// parameters of a class and the parameters of a case class's first
// list; for each its access as written, the path of the types it is
// nested in, its signature up to the body, its parameter types, its
// doc comment and its extent. Bodies are read only for call sites: a
// call names what it calls, a selection that is not called is a use,
// and `new T(…)` is a call of T. A file with syntax errors keeps every
// declaration the parse still gives.
package scala

import (
	"path"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tsscala "github.com/tree-sitter/tree-sitter-scala/bindings/go"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// Extensions lists the file extensions this module claims: the only
// place they are named.
var Extensions = []string{".scala", ".sc"}

// langName is this module's value for an entry's Lang attribute.
const langName = "scala"

// scopePublic is the access of a declaration with no access modifier;
// any other access is the modifier as written, its qualifier included
// ("private[server]", "protected[this]").
const scopePublic = "public"

var language = sitter.NewLanguage(tsscala.Language())

// Extract reports whether f is a Scala file and, if so, returns its own
// entry, one entry per declaration and its call sites. A file that does
// not parse cleanly is still handled: what the parse gives is kept.
func Extract(f scanner.File, project string, assignments map[string]string) (entries []entry.Entry, calls []entry.Call, handled bool, err error) {
	if !handles(f.Path) {
		return nil, nil, false, nil
	}
	content, err := f.Content()
	if err != nil {
		return nil, nil, false, err
	}
	es, cs := extract(f.Path, project, content)
	return es, cs, true, nil
}

// extract parses content as the file at p.
func extract(p, project string, content []byte) ([]entry.Entry, []entry.Call) {
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(language); err != nil {
		panic(err) // the grammar this package links is always loadable
	}
	t := parser.Parse(content, nil)
	defer t.Close()
	w := &walker{
		src:     content,
		path:    p,
		project: project,
		test:    isTestFile(p),
		lines:   strings.Split(string(content), "\n"),
	}
	root := t.RootNode()
	w.statements(root, nil)
	file := entry.FileEntry(p, project, langName)
	file.Test = w.test
	w.sites(root, false)
	for i := range w.out {
		w.out[i].Role = roleOf(w.out[i].Kind)
	}
	return append([]entry.Entry{file}, w.out...), w.callSites()
}

// walker turns one parse into entries and call sites.
type walker struct {
	src     []byte
	path    string
	project string
	test    bool
	lines   []string
	pkg     string // the package the statements being read are in
	out     []entry.Entry
	spans   []span
	calls   []entry.Call
}

// owner is the type a member is declared in.
type owner struct {
	path     []string // enclosing type names, outermost first, this one last
	kind     string
	exported bool
}

// span is a declaration's extent, in lines, with the name a call inside
// it is attributed to (Call.In).
type span struct {
	in         string
	from, upto int
}

// declKinds maps a declaration node to the kind its entry carries.
var declKinds = map[string]string{
	"class_definition":     "class",
	"object_definition":    "object",
	"trait_definition":     "trait",
	"enum_definition":      "enum",
	"function_definition":  "def",
	"function_declaration": "def",
	"val_definition":       "val",
	"val_declaration":      "val",
	"var_definition":       "var",
	"var_declaration":      "var",
	"type_definition":      "type",
	"given_definition":     "given",
	"package_object":       "package object",
}

// statements reads the declarations among n's children: a compilation
// unit, a package body, or a type's template body (own set).
func (w *walker) statements(n *sitter.Node, own *owner) {
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		switch k := c.Kind(); {
		case k == "package_clause":
			name := compact(w.text(c.ChildByFieldName("name")))
			if body := c.ChildByFieldName("body"); body != nil {
				saved := w.pkg
				w.pkg = joinDot(w.pkg, name)
				w.statements(body, own)
				w.pkg = saved
			} else {
				w.pkg = joinDot(w.pkg, name)
			}
		case declKinds[k] != "":
			w.declare(c, own)
		case k == "enum_case_definitions" && own != nil:
			for j := uint(0); j < c.ChildCount(); j++ {
				if cs := c.Child(j); cs.Kind() == "simple_enum_case" || cs.Kind() == "full_enum_case" {
					w.add(cs, cs, c, cs.ChildByFieldName("name"), "case", own, cs.ChildByFieldName("body"))
				}
			}
		case k == "ERROR" || k == "template_body" || k == "enum_body":
			w.statements(c, own)
		}
	}
}

// declare adds n's entries — one per name it binds — and, for a type,
// its parameters and its members.
func (w *walker) declare(n *sitter.Node, own *owner) {
	kind := declKinds[n.Kind()]
	if hasChild(n, "case") {
		kind = "case " + kind
	}
	switch n.Kind() {
	case "val_definition", "var_definition":
		for _, name := range bound(n.ChildByFieldName("pattern")) {
			w.add(n, n, n, name, kind, own, n.ChildByFieldName("value"))
		}
		return
	case "val_declaration", "var_declaration":
		for i := uint(0); i < n.ChildCount(); i++ {
			if n.FieldNameForChild(uint32(i)) == "name" {
				w.add(n, n, n, n.Child(i), kind, own, nil)
			}
		}
		return
	case "function_definition", "function_declaration", "type_definition":
		w.add(n, n, n, n.ChildByFieldName("name"), kind, own, n.ChildByFieldName("body"))
		return
	case "given_definition":
		w.add(n, n, n, n.ChildByFieldName("name"), kind, own, n.ChildByFieldName("body"))
		return
	}
	// a type: class, object, trait, enum, package object
	e := w.add(n, n, n, n.ChildByFieldName("name"), kind, own, n.ChildByFieldName("body"))
	if e == nil {
		return
	}
	e.Extends = w.parents(n)
	inner := &owner{kind: kind, exported: e.Exported}
	if own != nil {
		inner.path = append(inner.path, own.path...)
	}
	inner.path = append(inner.path, e.Name)
	first := true
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.Kind() != "class_parameters" {
			continue
		}
		for j := uint(0); j < c.ChildCount(); j++ {
			p := c.Child(j)
			if p.Kind() != "class_parameter" {
				continue
			}
			pk := ""
			switch {
			case hasChild(p, "val"):
				pk = "val"
			case hasChild(p, "var"):
				pk = "var"
			case first && strings.HasPrefix(kind, "case "):
				pk = "val" // a case class's first list is its fields
			}
			if pk != "" {
				w.add(p, p, p, p.ChildByFieldName("name"), pk, inner, nil)
			}
		}
		first = false
	}
	if body := n.ChildByFieldName("body"); body != nil {
		w.statements(body, inner)
	}
}

// add appends the entry for name, declared by decl (its signature, its
// access, its parameters), whose extent is outer's and whose doc
// comment is above docAt; body, when non-nil, is where its signature
// ends. It returns the entry, or nil when name is missing.
func (w *walker) add(decl, outer, docAt, name *sitter.Node, kind string, own *owner, body *sitter.Node) *entry.Entry {
	nm := ""
	if name != nil && !name.IsMissing() {
		nm = strings.Trim(w.text(name), "`")
	}
	if nm == "" && decl.Kind() == "given_definition" {
		nm = givenName(w, decl)
	}
	if nm == "" {
		return nil
	}
	start := int(outer.StartPosition().Row)
	doc, docRow, ok := w.docComment(docAt)
	if ok {
		start = docRow
	}
	nameRow := int(outer.StartPosition().Row)
	if name != nil {
		nameRow = int(name.StartPosition().Row)
	}
	scope := w.access(decl)
	e := entry.Entry{
		Path:      w.path,
		Name:      nm,
		Kind:      kind,
		Project:   w.project,
		Doc:       firstLine(doc),
		DocText:   doc,
		Ext:       strings.TrimPrefix(path.Ext(w.path), "."),
		Lang:      langName,
		Scope:     scope,
		Exported:  scope == scopePublic && (own == nil || own.exported),
		Position:  []entry.Position{{Name: "package", Value: w.pkg}},
		Line:      start + 1,
		EndLine:   lastRow(outer) + 1,
		LineText:  w.line(nameRow),
		Test:      w.test,
		Signature: w.signature(decl, body),
		Params:    w.params(decl),
		Typed:     typed(decl),
		Body:      w.bodyHash(body),
	}
	in := nm
	if own != nil {
		e.Position = append(e.Position, entry.Position{Name: own.kind, Value: own.path[len(own.path)-1]})
		e.Owner = strings.Join(own.path, ".")
		e.OwnerIsPackage = own.kind == "package object"
		in = e.Owner + "." + nm
	}
	w.spans = append(w.spans, span{in, e.Line, e.EndLine})
	w.out = append(w.out, e)
	return &w.out[len(w.out)-1]
}

// typed is Typed for the declaration n, by the field of
// tree-sitter-scala's rule that holds its type:
//   - val_definition, var_definition (`val x: T = …`): its type field,
//     optional in the rule — written when present, else unwritten;
//   - function_definition, function_declaration (`def f(…): T`): its
//     return_type field, optional — written when present, else
//     unwritten (a procedure or a result left to inference);
//   - class_parameter (a class's val or var parameter): its type field,
//     optional;
//   - val_declaration, var_declaration (abstract `val x: T`): type is
//     required, so always written;
//   - given_definition: return_type is required, so always written;
//   - class, object, trait, enum, enum case, type, package object: ""
//     — a kind with no type of its own.
func typed(n *sitter.Node) string {
	field := ""
	switch n.Kind() {
	case "val_definition", "var_definition", "class_parameter":
		field = "type"
	case "function_definition", "function_declaration":
		field = "return_type"
	case "val_declaration", "var_declaration", "given_definition":
		return entry.TypeWritten
	default:
		return ""
	}
	if n.ChildByFieldName(field) != nil {
		return entry.TypeWritten
	}
	return entry.TypeUnwritten
}

// bodyHash is Body for body, a declaration's initializer or body: the
// hash of its tokens as written, comments left out, a string literal
// one token; "" when body is nil.
func (w *walker) bodyHash(body *sitter.Node) string {
	if body == nil {
		return ""
	}
	var toks []string
	var walk func(c *sitter.Node)
	walk = func(c *sitter.Node) {
		switch c.Kind() {
		case "comment", "block_comment":
			return
		}
		if c.ChildCount() == 0 || strings.HasSuffix(c.Kind(), "string") {
			if c.EndByte() > c.StartByte() {
				toks = append(toks, w.text(c))
			}
			return
		}
		for i := uint(0); i < c.ChildCount(); i++ {
			walk(c.Child(i))
		}
	}
	walk(body)
	return entry.BodyHash(toks)
}

// access is n's access modifier as written, whitespace removed, or
// "public" when it has none.
func (w *walker) access(n *sitter.Node) string {
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.Kind() != "modifiers" {
			continue
		}
		for j := uint(0); j < c.ChildCount(); j++ {
			if m := c.Child(j); m.Kind() == "access_modifier" {
				return compact(w.text(m))
			}
		}
	}
	return scopePublic
}

// params is n's parameter types: one parenthesised list per parameter
// list, each type with its whitespace removed.
func (w *walker) params(n *sitter.Node) string {
	var b strings.Builder
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.Kind() != "parameters" || n.FieldNameForChild(uint32(i)) != "parameters" {
			continue
		}
		var types []string
		for j := uint(0); j < c.ChildCount(); j++ {
			p := c.Child(j)
			if p.Kind() != "parameter" {
				continue
			}
			types = append(types, compact(w.tokens(p.ChildByFieldName("type"), nil)))
		}
		b.WriteString("(" + strings.Join(types, ",") + ")")
	}
	return b.String()
}

// parents is the types n's extends clause names.
func (w *walker) parents(n *sitter.Node) []string {
	ext := n.ChildByFieldName("extend")
	if ext == nil {
		return nil
	}
	var out []string
	for i := uint(0); i < ext.ChildCount(); i++ {
		c := ext.Child(i)
		if ext.FieldNameForChild(uint32(i)) == "type" && c.IsNamed() {
			out = append(out, w.tokens(c, nil))
		}
	}
	return out
}

// signature is n from its start up to body (all of n when body is nil),
// comments and annotations dropped, a trailing "=" dropped, whitespace
// normalised.
func (w *walker) signature(n, body *sitter.Node) string {
	s := w.tokens(n, body)
	return strings.TrimSpace(strings.TrimSuffix(s, "="))
}

// tokens writes n's tokens, up to stop when stop is non-nil, as one line
// in a canonical spacing that depends on the tokens alone, never on the
// layout they were written in: comments and annotations are left out,
// a string is one token.
func (w *walker) tokens(n, stop *sitter.Node) string {
	if n == nil {
		return ""
	}
	end := n.EndByte()
	if stop != nil {
		end = stop.StartByte()
	}
	var toks []string
	var walk func(c *sitter.Node)
	walk = func(c *sitter.Node) {
		if c.StartByte() >= end {
			return
		}
		switch c.Kind() {
		case "annotation", "comment", "block_comment":
			return
		}
		if c.ChildCount() == 0 || strings.HasSuffix(c.Kind(), "string") {
			if c.EndByte() > c.StartByte() {
				toks = append(toks, strings.Join(strings.Fields(w.text(c)), " "))
			}
			return
		}
		for i := uint(0); i < c.ChildCount(); i++ {
			walk(c.Child(i))
		}
	}
	walk(n)
	return joinTokens(toks)
}

// joinTokens joins tokens with the spacing Scala is usually written in:
// none inside brackets and parentheses, before , : . # or an applied
// ( or [, after . # @ or a variance sign; one space anywhere else.
func joinTokens(toks []string) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 && space(toks, i) {
			b.WriteByte(' ')
		}
		b.WriteString(t)
	}
	return b.String()
}

func space(toks []string, i int) bool {
	prev, cur := toks[i-1], toks[i]
	switch cur {
	case ")", "]", ",", ".", "#":
		return false
	case ":":
		return isSymbolic(prev) // `def +: …` keeps its space
	case "(", "[":
		if cur == "[" && (prev == "private" || prev == "protected") {
			return false // an access qualifier: private[pkg]
		}
		if prev != "" && !keywords[prev] && (isWord(prev[len(prev)-1]) || prev == ")" || prev == "]") {
			return false
		}
	}
	switch prev {
	case "(", "[", ".", "#", "@":
		return false
	case "+", "-":
		if i > 1 && (toks[i-2] == "[" || toks[i-2] == ",") {
			return false
		}
	}
	return true
}

// keywords are the Scala words a parenthesis after them does not apply.
var keywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`abstract case catch class def do else enum extends final finally for given
		if implicit import lazy match new object override package private protected return sealed then throw
		trait try type using val var while with yield`) {
		keywords[k] = true
	}
}

func isWord(c byte) bool {
	return c == '_' || c == '$' || c == '`' || c == '"' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// isSymbolic reports whether t is an operator name, not a word or a
// bracket.
func isSymbolic(t string) bool {
	if t == "" || isWord(t[len(t)-1]) {
		return false
	}
	switch t {
	case "(", ")", "[", "]", ",", "{", "}":
		return false
	}
	return true
}

// bound is the names a val or var pattern binds: the identifier, each of
// `a, b`, or each name inside a tuple or extractor pattern.
func bound(p *sitter.Node) []*sitter.Node {
	if p == nil {
		return nil
	}
	if p.Kind() == "identifier" || p.Kind() == "operator_identifier" {
		return []*sitter.Node{p}
	}
	var out []*sitter.Node
	for i := uint(0); i < p.ChildCount(); i++ {
		c := p.Child(i)
		switch c.Kind() {
		case "identifier", "operator_identifier":
			out = append(out, c)
		case "tuple_pattern", "identifiers", "case_class_pattern", "typed_pattern", "capture_pattern", "infix_pattern":
			out = append(out, bound(c)...)
		}
	}
	return out
}

// givenName is the name Scala gives an anonymous given: "given_" and
// the words of its type joined by "_".
func givenName(w *walker, n *sitter.Node) string {
	t := n.ChildByFieldName("return_type")
	if t == nil {
		return ""
	}
	f := strings.FieldsFunc(w.text(t), func(r rune) bool { return r < 0x80 && !isWord(byte(r)) })
	return "given_" + strings.Join(f, "_")
}

// docComment is the comment directly above n — a /** … */ block, or a
// run of // lines — its markers stripped, and the row it starts on.
func (w *walker) docComment(n *sitter.Node) (string, int, bool) {
	row := int(n.StartPosition().Row)
	var parts []string
	first := row
	for p := n.PrevSibling(); p != nil; p = p.PrevSibling() {
		k := p.Kind()
		if k != "comment" && k != "block_comment" {
			break
		}
		if lastRow(p) != first-1 {
			break
		}
		if q := p.PrevSibling(); q != nil && lastRow(q) >= int(p.StartPosition().Row) {
			break // code before it on its first line
		}
		s := w.text(p)
		line := strings.HasPrefix(s, "//")
		if !line && !strings.HasPrefix(s, "/**") {
			break
		}
		if len(parts) > 0 && !line {
			break // a /** */ block above a run of // lines ends the run
		}
		parts = append([]string{commentText(s)}, parts...)
		first = int(p.StartPosition().Row)
		if !line {
			break
		}
	}
	if len(parts) == 0 {
		return "", 0, false
	}
	return strings.TrimSpace(strings.Join(parts, "\n")), first, true
}

// commentText strips a comment's markers: `//`, `/*`, `/**`, `*/`, and a
// leading `*` on each line of a block.
func commentText(s string) string {
	if strings.HasPrefix(s, "//") {
		return strings.TrimSpace(strings.TrimPrefix(s, "//"))
	}
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "/*"), "*"), "*/")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		lines[i] = strings.TrimSpace(strings.TrimPrefix(l, "*"))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// sites records every call and use under n. fn is whether n is the
// function a call applies, which is not also a use.
func (w *walker) sites(n *sitter.Node, fn bool) {
	switch n.Kind() {
	case "comment", "block_comment", "annotation", "import_declaration":
		return
	case "call_expression":
		f := n.ChildByFieldName("function")
		for f != nil && f.Kind() == "generic_function" {
			f = f.ChildByFieldName("function")
		}
		at := n.ChildByFieldName("arguments")
		if at == nil {
			at = f
		}
		if f != nil {
			switch f.Kind() {
			case "identifier", "operator_identifier":
				w.site(f, "", at, false)
			case "field_expression":
				w.site(f.ChildByFieldName("field"), w.qualifier(f.ChildByFieldName("value")), at, false)
			}
		}
		for i := uint(0); i < n.ChildCount(); i++ {
			c := n.Child(i)
			w.sites(c, n.FieldNameForChild(uint32(i)) == "function")
		}
		return
	case "generic_function":
		for i := uint(0); i < n.ChildCount(); i++ {
			c := n.Child(i)
			w.sites(c, fn && n.FieldNameForChild(uint32(i)) == "function")
		}
		return
	case "instance_expression":
		for i := uint(0); i < n.ChildCount(); i++ {
			if c := n.Child(i); c.IsNamed() && c.Kind() != "arguments" && c.Kind() != "template_body" {
				if t := typeName(c); t != nil {
					w.site(t, "", t, false)
				}
				break
			}
		}
	case "infix_expression":
		if op := n.ChildByFieldName("operator"); op != nil && op.Kind() == "identifier" {
			w.site(op, w.qualifier(n.ChildByFieldName("left")), op, false)
		}
	case "field_expression":
		if !fn {
			w.site(n.ChildByFieldName("field"), w.qualifier(n.ChildByFieldName("value")), n.ChildByFieldName("field"), true)
		}
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		w.sites(n.Child(i), false)
	}
}

// site records a call (or a use) of name, qualified by via, on the line
// at starts on.
func (w *walker) site(name *sitter.Node, via string, at *sitter.Node, use bool) {
	if name == nil || name.IsMissing() {
		return
	}
	nm := strings.Trim(w.text(name), "`")
	if nm == "" {
		return
	}
	line := int(at.StartPosition().Row) + 1
	w.calls = append(w.calls, entry.Call{Path: w.path, Name: nm, Line: line, Via: via, Test: w.test, Text: w.line(line - 1), Use: use, Self: via == "this"})
}

// qualifier is the last name in n: the identifier itself, the field a
// selection ends in, or what a call or type application applies.
func (w *walker) qualifier(n *sitter.Node) string {
	for n != nil {
		switch n.Kind() {
		case "identifier", "this", "super", "type_identifier":
			return strings.Trim(w.text(n), "`")
		case "field_expression":
			n = n.ChildByFieldName("field")
		case "call_expression", "generic_function":
			n = n.ChildByFieldName("function")
		case "parenthesized_expression":
			n = n.NamedChild(0)
		default:
			return ""
		}
	}
	return ""
}

// typeName is the name node of the type n writes: T in T, a.b.T, T[U].
func typeName(n *sitter.Node) *sitter.Node {
	for n != nil {
		switch n.Kind() {
		case "type_identifier", "identifier":
			return n
		case "generic_type":
			n = n.ChildByFieldName("type")
		case "stable_type_identifier":
			n = n.NamedChild(n.NamedChildCount() - 1)
		default:
			return nil
		}
	}
	return nil
}

// callSites is the recorded sites, one per name, line and kind, in line
// order, each attributed to the innermost declaration it is inside.
func (w *walker) callSites() []entry.Call {
	sort.SliceStable(w.calls, func(i, j int) bool {
		if w.calls[i].Line != w.calls[j].Line {
			return w.calls[i].Line < w.calls[j].Line
		}
		return w.calls[i].Name < w.calls[j].Name
	})
	var out []entry.Call
	seen := map[entry.Call]bool{}
	for _, c := range w.calls {
		k := entry.Call{Name: c.Name, Line: c.Line, Use: c.Use}
		if seen[k] {
			continue
		}
		seen[k] = true
		c.In = w.enclosing(c.Line)
		out = append(out, c)
	}
	return out
}

// enclosing is the innermost declaration whose extent holds line.
func (w *walker) enclosing(line int) string {
	in, best := "", -1
	for _, s := range w.spans {
		if s.from <= line && line <= s.upto && (best < 0 || s.upto-s.from < best) {
			in, best = s.in, s.upto-s.from
		}
	}
	return in
}

func (w *walker) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return string(w.src[n.StartByte():n.EndByte()])
}

// line is row's text, trimmed.
func (w *walker) line(row int) string {
	if row < 0 || row >= len(w.lines) {
		return ""
	}
	return strings.TrimSpace(w.lines[row])
}

// lastRow is the 0-based row n's last character is on.
func lastRow(n *sitter.Node) int {
	sp, ep := n.StartPosition(), n.EndPosition()
	if ep.Column == 0 && ep.Row > sp.Row {
		return int(ep.Row) - 1
	}
	return int(ep.Row)
}

func hasChild(n *sitter.Node, kind string) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.Child(i).Kind() == kind {
			return true
		}
	}
	return false
}

// compact is s with all whitespace removed.
func compact(s string) string {
	return strings.Join(strings.Fields(s), "")
}

func joinDot(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// isTestFile reports whether p is a test file by the conventions sbt
// and Scala test frameworks use: under src/test, src/it or
// src/multi-jvm, or named *Spec, *Test, *Tests or *Suite.
func isTestFile(p string) bool {
	for _, d := range []string{"src/test/", "src/it/", "src/multi-jvm/"} {
		if strings.HasPrefix(p, d) || strings.Contains(p, "/"+d) {
			return true
		}
	}
	base := strings.TrimSuffix(strings.TrimSuffix(path.Base(p), ".scala"), ".sc")
	for _, s := range []string{"Spec", "Test", "Tests", "Suite"} {
		if strings.HasSuffix(base, s) {
			return true
		}
	}
	return false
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

// roleOf is the role of a declaration of kind: a type alias is not
// called, an object is called but not constructed, everything else
// (a val may hold a function) is reached by a call.
func roleOf(kind string) string {
	switch kind {
	case "type":
		return entry.RoleType
	case "object":
		return entry.RoleSingleton
	}
	return entry.RoleCall
}
