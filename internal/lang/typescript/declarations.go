package typescript

import (
	"path"
	"strings"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// Scope words, TypeScript's own: a top-level declaration is
// exported or local to its module; a class member carries its
// accessibility.
const (
	scopeExported = "exported"
	scopeModule   = "module"
	scopePublic   = "public"
	scopePrivate  = "private"
)

// walker turns one mirrored tree into entries. It reads declarations'
// structure only — the statements a declaration can be, the members a
// class, interface or enum body holds — and never the inside of a body,
// an expression or a type (grammar/README.md: those are what the
// derived grammar cuts). Everything else comes from the leaves.
type walker struct {
	t       *tree
	path    string
	project string
	test    bool
	dts     bool
	lines   []string
	base    []entry.Position
	out     []entry.Entry
	sigs    map[int]bool // out indexes that are overload signatures
	spans   []span
	// comments indexes the leaves that are comments, by the row they
	// end on, for the doc-comment search.
	comments map[uint32][]int32
	// record, when set, is told each declaration's node and the nodes
	// read for it.
	record func(t *tree, decl int32, read []int32)
}

// span is a declaration's extent with the name a call inside it is
// attributed to (Call.In).
type span struct {
	in         string
	from, upto int
}

// owner is where a member is declared: the Position pair it carries and
// whether the owner itself is exported.
type owner struct {
	pos      entry.Position
	exported bool
}

func (w *walker) run() {
	w.comments = make(map[uint32][]int32)
	for i, l := range w.t.leaves {
		if isComment(w.t.nodes[l].kind) {
			r := w.t.lastRow(l)
			w.comments[r] = append(w.comments[r], int32(i))
		}
	}
	w.sigs = make(map[int]bool)
	w.statements(0, nil, false)
	w.fold()
}

// fold merges each overload signature into the declaration of the same
// name that follows it — the next signature or the implementation — so
// a function with overloads is one entry whose extent starts at its
// first signature. The first
// line and the doc comment come from the first signature that has them.
func (w *walker) fold() {
	var out []entry.Entry
	for i := 0; i < len(w.out); i++ {
		e := w.out[i]
		if w.sigs[i] && i+1 < len(w.out) && sameDecl(e, w.out[i+1]) {
			next := &w.out[i+1]
			next.Line, next.LineText = e.Line, e.LineText
			// every overload signature is the declaration's, the
			// implementation's last
			next.Signature = e.Signature + "; " + next.Signature
			// the signatures are the type callers see: the
			// implementation's own result type is not
			if !w.sigs[i+1] || e.Typed == entry.TypeUnwritten {
				next.Typed = e.Typed
			}
			if e.DocText != "" {
				next.Doc, next.DocText = e.Doc, e.DocText
			}
			if e.EndLine > next.EndLine {
				next.EndLine = e.EndLine
			}
			continue
		}
		out = append(out, e)
	}
	w.out = out
}

// sameDecl reports whether a and b declare the same name in the same
// place: what an overload signature and its next one share.
func sameDecl(a, b entry.Entry) bool {
	if a.Name != b.Name || a.Kind != b.Kind || len(a.Position) != len(b.Position) {
		return false
	}
	for i := range a.Position {
		if a.Position[i] != b.Position[i] {
			return false
		}
	}
	return true
}

// statements reads the declarations among n's children: program, a
// namespace or module body, an ERROR node (a file with syntax errors
// keeps every declaration the parse still gives).
func (w *walker) statements(n int32, own *owner, ambient bool) {
	for _, c := range w.t.nodes[n].children {
		w.statement(c, c, own, false, ambient)
	}
}

// statement reads one statement: outer is the node the declaration's
// extent starts at (an export or declare wrapper), n the declaration.
func (w *walker) statement(outer, n int32, own *owner, exported, ambient bool) {
	t := w.t
	switch t.nodes[n].kind {
	case "ERROR":
		w.statements(n, own, ambient)
	case "export_statement":
		if d := t.child(n, "declaration"); d >= 0 {
			w.statement(outer, d, own, true, ambient)
			return
		}
		// export = x; export default x: no declaration of a name here,
		// except `export default function f` / `class C`, held unnamed
		// under value or as a direct child.
		for _, c := range t.nodes[n].children {
			switch t.nodes[c].kind {
			case "function_declaration", "generator_function_declaration", "class_declaration", "abstract_class_declaration":
				w.statement(outer, c, own, true, ambient)
			}
		}
	case "ambient_declaration":
		for _, c := range t.nodes[n].children {
			switch {
			case t.nodes[c].kind == "statement_block":
				// declare global { … }: its declarations are global
				w.statements(c, own, true)
			case t.nodes[c].named && !isComment(t.nodes[c].kind):
				w.statement(outer, c, own, exported, true)
			}
		}
	case "expression_statement":
		// a namespace is an expression in this grammar
		for _, c := range t.nodes[n].children {
			if k := t.nodes[c].kind; k == "internal_module" || k == "module" {
				w.statement(outer, c, own, exported, ambient)
			}
		}
	case "function_declaration", "generator_function_declaration", "function_signature":
		w.declare(outer, n, t.child(n, "name"), "function", own, exported, ambient, true)
	case "class_declaration", "abstract_class_declaration":
		name := t.child(n, "name")
		e := w.declare(outer, n, name, "class", own, exported, ambient, false)
		if e != nil {
			e.Extends = w.heritage(n)
		}
		if body := t.child(n, "body"); body >= 0 && e != nil {
			w.classBody(body, &owner{entry.Position{Name: "class", Value: e.Name}, e.Exported})
		}
	case "interface_declaration":
		e := w.declare(outer, n, t.child(n, "name"), "interface", own, exported, ambient, false)
		if e != nil {
			e.Extends = w.heritage(n)
		}
		if body := t.child(n, "body"); body >= 0 && e != nil {
			w.typeMembers(body, &owner{entry.Position{Name: "interface", Value: e.Name}, e.Exported})
		}
	case "type_alias_declaration":
		w.declare(outer, n, t.child(n, "name"), "type", own, exported, ambient, false)
	case "enum_declaration":
		e := w.declare(outer, n, t.child(n, "name"), "enum", own, exported, ambient, false)
		if body := t.child(n, "body"); body >= 0 && e != nil {
			w.enumBody(body, &owner{entry.Position{Name: "enum", Value: e.Name}, e.Exported})
		}
	case "internal_module", "module":
		kind := "namespace"
		if t.nodes[n].kind == "module" {
			kind = "module"
		}
		name := t.child(n, "name")
		e := w.declare(outer, n, name, kind, own, exported, ambient, false)
		if body := t.child(n, "body"); body >= 0 && e != nil {
			w.statements(body, &owner{entry.Position{Name: "namespace", Value: e.Name}, e.Exported}, ambient || kind == "module")
		}
	case "lexical_declaration", "variable_declaration":
		kind := "var"
		if t.nodes[n].kind == "lexical_declaration" {
			kind = "let"
			if k := t.child(n, "kind"); k >= 0 {
				kind = t.text(k)
			}
		}
		first := true
		for _, d := range t.nodes[n].children {
			if t.nodes[d].kind != "variable_declarator" {
				continue
			}
			from := d
			if first {
				from = outer
			}
			for _, name := range w.bindingNames(t.child(d, "name")) {
				w.declareAt(from, d, name, kind, own, exported, ambient, true)
			}
			first = false
		}
	}
}

// bindingNames is every name a declarator's binding introduces: the
// identifier itself, or each one a destructuring pattern names.
func (w *walker) bindingNames(n int32) []int32 {
	if n < 0 {
		return nil
	}
	t := w.t
	switch t.nodes[n].kind {
	case "identifier":
		return []int32{n}
	case "object_pattern", "array_pattern":
		var out []int32
		for _, c := range t.nodes[n].children {
			switch t.nodes[c].kind {
			case "shorthand_property_identifier_pattern", "identifier":
				out = append(out, c)
			case "pair_pattern":
				out = append(out, w.bindingNames(t.child(c, "value"))...)
			case "object_pattern", "array_pattern", "rest_pattern", "assignment_pattern", "object_assignment_pattern":
				out = append(out, w.bindingNames(c)...)
			}
		}
		return out
	case "rest_pattern":
		for _, c := range t.nodes[n].children {
			if t.nodes[c].named {
				return w.bindingNames(c)
			}
		}
	case "assignment_pattern":
		return w.bindingNames(t.child(n, "left"))
	case "object_assignment_pattern":
		return w.bindingNames(t.child(n, "left"))
	}
	return nil
}

// classBody reads a class's members.
func (w *walker) classBody(body int32, own *owner) {
	t := w.t
	for _, m := range t.nodes[body].children {
		switch t.nodes[m].kind {
		case "method_definition":
			kind := "method"
			for _, c := range t.nodes[m].children {
				if k := t.nodes[c].kind; (k == "get" || k == "set") && !t.nodes[c].named {
					kind = "accessor"
				}
			}
			name := t.child(m, "name")
			if name >= 0 && t.text(name) == "constructor" {
				kind = "constructor"
			}
			w.member(m, name, kind, own, true)
		case "method_signature", "abstract_method_signature":
			kind := "method"
			for _, c := range t.nodes[m].children {
				if k := t.nodes[c].kind; (k == "get" || k == "set") && !t.nodes[c].named {
					kind = "accessor"
				}
			}
			w.member(m, t.child(m, "name"), kind, own, true)
		case "public_field_definition":
			w.member(m, t.child(m, "name"), "property", own, true)
		case "ERROR":
			w.classBody(m, own)
		}
	}
}

// typeMembers reads an interface's members.
func (w *walker) typeMembers(body int32, own *owner) {
	t := w.t
	for _, m := range t.nodes[body].children {
		switch t.nodes[m].kind {
		case "property_signature":
			w.member(m, t.child(m, "name"), "property", own, false)
		case "method_signature":
			w.member(m, t.child(m, "name"), "method", own, false)
		case "ERROR":
			w.typeMembers(m, own)
		}
	}
}

// enumBody reads an enum's members.
func (w *walker) enumBody(body int32, own *owner) {
	t := w.t
	for _, m := range t.nodes[body].children {
		switch t.nodes[m].kind {
		case "property_identifier", "string", "number":
			w.member(m, m, "member", own, false)
		case "enum_assignment":
			w.member(m, t.child(m, "name"), "member", own, false)
		case "ERROR":
			w.enumBody(m, own)
		}
	}
}

// member declares one member of own: its accessibility is its scope,
// and it is exported when its owner is and it is public.
func (w *walker) member(m, name int32, kind string, own *owner, class bool) {
	if name < 0 {
		return
	}
	scope := scopePublic
	read := []int32{}
	if class {
		for _, c := range w.t.nodes[m].children {
			if w.t.nodes[c].kind == "accessibility_modifier" {
				scope = w.t.text(c)
				read = append(read, c)
			}
		}
		if w.t.nodes[name].kind == "private_property_identifier" {
			scope = scopePrivate
		}
	}
	e := w.entry(m, m, name, kind, read)
	if e == nil {
		return
	}
	e.Scope = scope
	e.Exported = own.exported && scope == scopePublic
	e.Position = append(append([]entry.Position(nil), w.base...), own.pos)
	if class {
		w.spans = append(w.spans, span{own.pos.Value + "." + e.Name, e.Line, e.EndLine})
	}
	if k := w.t.nodes[m].kind; k == "method_signature" || k == "abstract_method_signature" {
		w.sigs[len(w.out)] = true
	}
	w.out = append(w.out, *e)
}

// declare declares a statement-level name.
func (w *walker) declare(outer, n, name int32, kind string, own *owner, exported, ambient, body bool) *entry.Entry {
	return w.declareAt(outer, n, name, kind, own, exported, ambient, body)
}

// declareAt declares name with its extent from outer to n: a
// declarator's extent is its own, except the first's, which starts at
// the statement.
func (w *walker) declareAt(outer, n, name int32, kind string, own *owner, exported, ambient, body bool) *entry.Entry {
	if name < 0 {
		return nil
	}
	e := w.entry(outer, n, name, kind, nil)
	if e == nil {
		return nil
	}
	exp := exported || ambient || w.dts
	if own != nil {
		exp = exp && own.exported
		e.Position = append(append([]entry.Position(nil), w.base...), own.pos)
		e.OwnerIsPackage = own.pos.Name == "namespace"
	} else {
		e.Position = w.base
	}
	e.Exported = exp
	e.Scope = scopeModule
	if exp {
		e.Scope = scopeExported
	}
	if body {
		in := e.Name
		if own != nil {
			in = own.pos.Value + "." + e.Name
		}
		w.spans = append(w.spans, span{in, e.Line, e.EndLine})
	}
	if w.t.nodes[n].kind == "function_signature" {
		w.sigs[len(w.out)] = true
	}
	w.out = append(w.out, *e)
	return &w.out[len(w.out)-1]
}

// entry builds the entry for a declaration whose extent runs from
// outer's start to n's end and whose name is name; nil when the name is
// empty (a missing node).
func (w *walker) entry(outer, n, name int32, kind string, read []int32) *entry.Entry {
	t := w.t
	nm := declName(t, name)
	if nm == "" || t.nodes[name].missing {
		return nil
	}
	start := t.nodes[outer].row
	doc, docStart, docNodes := w.docComment(outer)
	if docNodes != nil {
		start = docStart
	}
	nameRow := int(t.nodes[name].row)
	text := ""
	if nameRow < len(w.lines) {
		text = strings.TrimSpace(w.lines[nameRow])
	}
	if w.record != nil {
		w.record(t, n, append(append(read, name, outer), docNodes...))
	}
	kw := ""
	if t.nodes[n].kind == "variable_declarator" {
		kw = kind
	}
	sig := w.signature(n, kw)
	if len(t.nodes[n].children) == 0 {
		sig = t.text(n) // an enum member written as its name alone
	}
	return &entry.Entry{
		Signature: sig,
		Params:    w.params(n),
		Typed:     w.typed(n, kind),
		Body:      w.bodyHash(n),
		Path:      w.path,
		Name:      nm,
		Kind:      kind,
		Project:   w.project,
		Doc:       firstLine(doc),
		DocText:   doc,
		Ext:       ext(w.path),
		Lang:      langName,
		Line:      int(start) + 1,
		LineText:  text,
		EndLine:   int(t.lastRow(n)) + 1,
		Test:      w.test,
	}
}

// typed is Typed for the declaration n of kind, by the
// field of tree-sitter-typescript's rule that holds its type, optional
// in every one of them:
//   - function_declaration, generator_function_declaration,
//     function_signature, method_definition, method_signature,
//     abstract_method_signature: return_type — written when present,
//     else unwritten; "" for a constructor and a set accessor, which
//     cannot state one. An overloaded function is written when every
//     overload signature states its result (fold), whatever its
//     implementation says;
//   - variable_declarator, public_field_definition, property_signature:
//     type — written when present, else unwritten;
//   - class, interface, type alias, enum, enum member, namespace,
//     module: "" — a kind with no type of its own.
func (w *walker) typed(n int32, kind string) string {
	t := w.t
	field := ""
	switch t.nodes[n].kind {
	case "function_declaration", "generator_function_declaration", "function_signature",
		"method_definition", "method_signature", "abstract_method_signature":
		if kind == "constructor" {
			return ""
		}
		for _, c := range t.nodes[n].children {
			if t.nodes[c].kind == "set" && !t.nodes[c].named {
				return ""
			}
		}
		field = "return_type"
	case "variable_declarator", "public_field_definition", "property_signature":
		field = "type"
	default:
		return ""
	}
	if t.child(n, field) >= 0 {
		return entry.TypeWritten
	}
	return entry.TypeUnwritten
}

// bodyHash is Body for n: the hash of the tokens n holds under its body
// and value fields — a function's or a class's body, an initializer, an
// aliased type, an enum member's value —, comments left out; "" when it
// has none.
func (w *walker) bodyHash(n int32) string {
	t := w.t
	var toks []string
	var walk func(c int32)
	walk = func(c int32) {
		nd := t.nodes[c]
		if isComment(nd.kind) {
			return
		}
		if len(nd.children) == 0 {
			if nd.end > nd.start {
				toks = append(toks, t.text(c))
			}
			return
		}
		for _, k := range nd.children {
			walk(k)
		}
	}
	for _, c := range t.nodes[n].children {
		if f := t.nodes[c].field; f == "body" || f == "value" {
			walk(c)
		}
	}
	return entry.BodyHash(toks)
}

// declName is a name node's name: an identifier's text, a string
// literal's contents.
func declName(t *tree, n int32) string {
	s := t.text(n)
	switch t.nodes[n].kind {
	case "string":
		if len(s) >= 2 {
			return s[1 : len(s)-1]
		}
	case "nested_identifier", "member_expression":
		return strings.Join(strings.Fields(s), "")
	}
	return s
}

// docComment is the comment immediately above the line outer starts on:
// a JSDoc block, or a run of `//` lines, with no blank line
// between it and the declaration, each comment alone on its lines. It
// returns the comment's text, the row it starts on, and its leaves. A
// plain `/* */` block is not a doc comment.
func (w *walker) docComment(outer int32) (string, uint32, []int32) {
	t := w.t
	row := t.nodes[outer].row
	var picked []int32
	for row > 0 {
		cs := w.comments[row-1]
		if len(cs) == 0 {
			break
		}
		li := int(cs[len(cs)-1])
		c := t.leaves[li]
		if li > 0 && t.lastRow(t.leaves[li-1]) >= t.nodes[c].row {
			break // code before it on its first line
		}
		if li+1 < len(t.leaves) && t.nodes[t.leaves[li+1]].row <= t.lastRow(c) {
			break // something after it on its last line
		}
		s := t.text(c)
		line := strings.HasPrefix(s, "//")
		if !line && !strings.HasPrefix(s, "/**") {
			break
		}
		if len(picked) > 0 && !line {
			break // a JSDoc block above a run of `//` lines ends the run
		}
		picked = append([]int32{c}, picked...)
		if !line {
			break
		}
		row = t.nodes[c].row
	}
	if len(picked) == 0 {
		return "", 0, nil
	}
	var parts []string
	for _, c := range picked {
		parts = append(parts, commentText(t.text(c)))
	}
	return strings.TrimSpace(strings.Join(parts, "\n")), t.nodes[picked[0]].row, picked
}

// commentText strips a comment's markers: `//`, `/*`, `/**`, `*/`, and a
// leading `*` on each line of a block.
func commentText(s string) string {
	if strings.HasPrefix(s, "//") {
		return strings.TrimSpace(strings.TrimPrefix(s, "//"))
	}
	s = strings.TrimPrefix(s, "/*")
	s = strings.TrimPrefix(s, "*")
	s = strings.TrimSuffix(s, "*/")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "*") {
			l = strings.TrimSpace(strings.TrimPrefix(l, "*"))
		}
		lines[i] = l
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func isComment(kind string) bool {
	return kind == "comment" || kind == "html_comment"
}

// ext is a path's extension without the dot, "d.ts" counted as "ts".
func ext(p string) string {
	return strings.TrimPrefix(path.Ext(p), ".")
}
