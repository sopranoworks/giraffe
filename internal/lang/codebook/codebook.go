// Package codebook extracts index entries from Codebook protocol
// definitions (.cb files) with the ANTLR parser in cbgrammar, generated
// from Codebook's grammar and kept here unchanged.
//
// It reads the declarations: messages (Protocol, Request, Response,
// Notificaiton) with their parameters, the three header kinds, types
// (Type, Dispatch Type and its cases) with their fields, enums and bit
// sets with their elements, constants, categories, state sets and the
// external types a file refers to. A file with syntax errors keeps every
// declaration the parser's own recovery still gives, and says how many
// errors there were.
package codebook

import (
	"path"
	"strconv"
	"strings"

	"github.com/antlr4-go/antlr/v4"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/lang/codebook/cbgrammar"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// Extensions lists the file extensions this module claims.
var Extensions = []string{".cb"}

// langName is this module's value for an entry's Lang attribute.
const langName = "codebook"

// Extract reports whether f is a Codebook file and, if so, returns its
// own entry and one entry per declaration. A file that does not parse
// cleanly is still handled: its file entry counts the syntax errors.
func Extract(f scanner.File, project string, assignments map[string]string) (entries []entry.Entry, calls []entry.Call, handled bool, err error) {
	if !strings.HasSuffix(f.Path, ".cb") {
		return nil, nil, false, nil
	}
	content, err := f.Content()
	if err != nil {
		return nil, nil, false, err
	}
	es, cs, _ := extract(f.Path, project, content)
	return es, cs, true, nil
}

// errorCount counts the syntax errors the lexer and the parser report.
type errorCount struct {
	*antlr.DefaultErrorListener
	n int
}

func (c *errorCount) SyntaxError(antlr.Recognizer, interface{}, int, int, string, antlr.RecognitionException) {
	c.n++
}

// extract parses content as the file at p: its entries, no call sites
// (a Codebook file calls nothing), and the number of syntax errors.
func extract(p, project string, content []byte) ([]entry.Entry, []entry.Call, int) {
	errs := &errorCount{DefaultErrorListener: antlr.NewDefaultErrorListener()}
	lexer := cbgrammar.NewCodebookLexer(antlr.NewInputStream(string(content)))
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(errs)
	parser := cbgrammar.NewCodebookParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
	parser.RemoveErrorListeners()
	parser.AddErrorListener(errs)
	root := parser.Codebook()

	w := &walker{
		path:     p,
		project:  project,
		src:      []rune(string(content)),
		lines:    strings.Split(string(content), "\n"),
		rules:    parser.RuleNames,
		docTaken: map[int]bool{},
	}
	w.docs(root)
	w.walk(root)
	file := entry.FileEntry(p, project, langName)
	file.SyntaxErrors = errs.n
	for i := range w.out {
		w.out[i].Role = roleOf(w.out[i].Kind)
	}
	return append([]entry.Entry{file}, w.out...), nil, errs.n
}

// roleOf is the role of a declaration of kind: a constant is a value, a
// member holds a value and is reached through its type, and every other
// declaration is a type of some kind.
func roleOf(kind string) string {
	switch kind {
	case "constant":
		return entry.RoleValue
	case "param", "result", "field", "embed", "element", "case":
		return entry.RoleData
	}
	return entry.RoleType
}

// doc is one documentation block: the lines it spans and its text.
type doc struct {
	first, last int
	text        string
	line        bool // a /// line, which a run of lines continues
}

type walker struct {
	path, project string
	src           []rune
	lines         []string
	rules         []string
	pkg           string
	docList       []doc
	docTaken      map[int]bool // the lines a declaration has taken its doc for
	out           []entry.Entry
}

// rule is the name of the rule n is a node of, "" for a token.
func (w *walker) rule(n antlr.Tree) string {
	if c, ok := n.(antlr.ParserRuleContext); ok {
		return w.rules[c.GetRuleIndex()]
	}
	return ""
}

// rulesOf are n's children that are nodes of the rule named name.
func (w *walker) rulesOf(n antlr.Tree, name string) []antlr.ParserRuleContext {
	var out []antlr.ParserRuleContext
	for _, c := range n.GetChildren() {
		if pc, ok := c.(antlr.ParserRuleContext); ok && w.rule(c) == name {
			out = append(out, pc)
		}
	}
	return out
}

// tokens are n's own tokens, those the parser read and not those it
// invented to recover.
func tokens(n antlr.Tree) []antlr.Token {
	var out []antlr.Token
	for _, c := range n.GetChildren() {
		if _, bad := c.(antlr.ErrorNode); bad {
			continue
		}
		if t, ok := c.(antlr.TerminalNode); ok {
			out = append(out, t.GetSymbol())
		}
	}
	return out
}

// first is the first of n's own tokens of one of types, nil when it has none.
func first(n antlr.Tree, types ...int) antlr.Token {
	for _, t := range tokens(n) {
		for _, ty := range types {
			if t.GetTokenType() == ty {
				return t
			}
		}
	}
	return nil
}

// nameAfter is the first identifier among n's own tokens after the one
// at index from in them, nil when there is none.
func nameAfter(n antlr.Tree, after antlr.Token, types ...int) antlr.Token {
	seen := after == nil
	for _, t := range tokens(n) {
		if !seen {
			seen = t == after
			continue
		}
		for _, ty := range types {
			if t.GetTokenType() == ty {
				return t
			}
		}
	}
	return nil
}

const (
	tID   = cbgrammar.CodebookParserID
	tSSID = cbgrammar.CodebookParserSSID
)

// text is the source from the start of from to the end of to.
func (w *walker) text(from, to antlr.Token) string {
	a, b := from.GetStart(), to.GetStop()
	if a < 0 || b < a || b >= len(w.src) {
		return ""
	}
	return strings.Join(strings.Fields(string(w.src[a:b+1])), " ")
}

// ident is a name as written, without the backquotes that let a keyword
// be one.
func ident(t antlr.Token) string {
	return strings.Trim(t.GetText(), "`")
}

// docs reads every documentation block of the tree: the parser puts one
// ahead of the first declaration into its header, so the declaration
// that follows is found by line, not by tree.
func (w *walker) docs(n antlr.Tree) {
	if c, ok := n.(antlr.ParserRuleContext); ok && w.rule(n) == "document_def" {
		s, e := c.GetStart(), c.GetStop()
		if s != nil && e != nil && s.GetStart() >= 0 && e.GetStop() < len(w.src) && s.GetStart() <= e.GetStop() {
			raw := string(w.src[s.GetStart() : e.GetStop()+1])
			w.docList = append(w.docList, doc{s.GetLine(), e.GetLine(), docText(raw), strings.HasPrefix(raw, "///")})
		}
		return
	}
	for _, c := range n.GetChildren() {
		w.docs(c)
	}
}

// docText strips a documentation block's markers: `///`, `/**`, `*/` and
// a leading `*` on each line of a block.
func docText(raw string) string {
	lines := strings.Split(raw, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(l, "///"), "/**"), "*/")
		lines[i] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "*"))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// docAbove is the documentation directly above line: a /** */ block, or
// a run of /// lines, and the line it starts on.
func (w *walker) docAbove(line int) (string, int, bool) {
	var parts []string
	start := line
	for {
		found := -1
		for i, d := range w.docList {
			if d.last == start-1 {
				found = i
				break
			}
		}
		if found < 0 {
			break
		}
		d := w.docList[found]
		if len(parts) > 0 && !d.line {
			break
		}
		parts = append([]string{d.text}, parts...)
		start = d.first
		if !d.line {
			break
		}
	}
	if len(parts) == 0 {
		return "", 0, false
	}
	return strings.TrimSpace(strings.Join(parts, "\n")), start, true
}

// add lists a declaration: its name token, the tokens it spans and the
// types it is nested in, outermost first. sig is its signature; pairs are
// position pairs it carries beyond its owner's, nil for none.
func (w *walker) add(kind string, name, from, to antlr.Token, own []string, sig string, pairs []entry.Position) {
	if name == nil || from == nil || to == nil {
		return
	}
	line := from.GetLine()
	var d string
	if !w.docTaken[line] { // the first declaration on a line is the one documented
		var first int
		var ok bool
		if d, first, ok = w.docAbove(line); ok {
			line = first
		}
	}
	w.docTaken[from.GetLine()] = true
	e := entry.Entry{
		Path:      w.path,
		Name:      ident(name),
		Kind:      kind,
		Project:   w.project,
		Doc:       strings.SplitN(d, "\n", 2)[0],
		DocText:   d,
		Ext:       strings.TrimPrefix(path.Ext(w.path), "."),
		Lang:      langName,
		Scope:     "public",
		Exported:  true,
		Position:  []entry.Position{{Name: "package", Value: w.pkg}},
		Line:      line,
		EndLine:   to.GetLine(),
		LineText:  w.lineText(name.GetLine()),
		Signature: sig,
	}
	if len(own) > 0 {
		e.Position = append(e.Position, entry.Position{Name: "type", Value: own[len(own)-1]})
		e.Owner = strings.Join(own, ".")
	}
	e.Position = append(e.Position, pairs...)
	w.out = append(w.out, e)
}

func (w *walker) lineText(line int) string {
	if line < 1 || line > len(w.lines) {
		return ""
	}
	return strings.TrimSpace(w.lines[line-1])
}

// walk finds the declarations under n.
func (w *walker) walk(n antlr.Tree) {
	pc, _ := n.(antlr.ParserRuleContext) // set for every rule the switch names
	switch w.rule(n) {
	case "package_def":
		w.packageDef(n)
		return
	case "custom_type_def":
		w.customType(pc, nil)
		return
	case "enum_def":
		w.enum(pc)
		return
	case "bitfield_def":
		w.bits(pc)
		return
	case "protocol_def", "response_def":
		w.message(pc)
		return
	case "protocol_header_def":
		w.header(pc)
		return
	case "category_def":
		w.simple(pc, "category", cbgrammar.CodebookParserCATEGORY)
		return
	case "constant_defs":
		for _, c := range w.rulesOf(n, "constant_def") {
			w.add("constant", first(c, tID), first(c, tID), c.GetStop(), nil, "", nil)
		}
		return
	case "stateset_defs":
		for _, c := range w.rulesOf(n, "stateset_def") {
			w.add("stateset", first(c, tSSID), first(c, tSSID), c.GetStop(), nil, "", nil)
		}
		return
	case "external_defs":
		for _, c := range w.rulesOf(n, "external_def") {
			w.add("external", first(c, tID, tSSID), c.GetStart(), c.GetStop(), nil, "", nil)
		}
		return
	}
	for _, c := range n.GetChildren() {
		w.walk(c)
	}
}

// packageDef records the package every declaration is in. The package
// comes first in a file, so it is known before any declaration is added.
func (w *walker) packageDef(n antlr.Tree) {
	if ids := w.rulesOf(n, "package_id"); len(ids) > 0 {
		w.pkg = ids[0].GetText()
	} else if s := first(n, cbgrammar.CodebookParserSTRING); s != nil {
		w.pkg = strings.Trim(s.GetText(), `"`)
	}
}

// simple lists a declaration named by the identifier after its keyword.
func (w *walker) simple(n antlr.ParserRuleContext, kind string, keyword int) {
	k := first(n, keyword)
	w.add(kind, nameAfter(n, k, tID), k, n.GetStop(), nil, "", nil)
}

// customType lists a Type, a Dispatch Type or a Reference Type, its
// fields and, for a dispatch, its cases; own is the types it is nested
// in, as a case of a dispatch is.
func (w *walker) customType(n antlr.ParserRuleContext, own []string) {
	kw := first(n, cbgrammar.CodebookParserTYPE)
	name := nameAfter(n, kw, tID)
	if name == nil {
		return
	}
	kind := "type"
	if first(n, cbgrammar.CodebookParserDISPATCH) != nil {
		kind = "dispatch"
	} else if first(n, cbgrammar.CodebookParserREFERENCE) != nil {
		kind = "reference"
	}
	if len(own) == 0 {
		w.add(kind, name, n.GetStart(), n.GetStop(), nil, "", nil)
	}
	in := append(append([]string{}, own...), ident(name))
	for _, l := range w.rulesOf(n, "type_def_list") {
		w.fields(l, in)
	}
	for _, c := range w.rulesOf(n, "dispatch_case_def") {
		for _, t := range w.rulesOf(c, "custom_type_def") {
			cn := nameAfter(t, first(t, cbgrammar.CodebookParserTYPE), tID)
			if cn == nil {
				continue
			}
			w.add("case", cn, c.GetStart(), c.GetStop(), in, "", nil)
			w.customType(t, in)
		}
	}
}

// fields lists the fields of a type_def_list under the types in own.
func (w *walker) fields(list antlr.ParserRuleContext, own []string) {
	for _, f := range w.rulesOf(list, "type_def") {
		if ts := tokens(f); len(ts) > 0 && (ts[0].GetTokenType() == cbgrammar.CodebookParserCLN || ts[0].GetTokenType() == cbgrammar.CodebookParserASTRSK) {
			// `: Type` or `*: Type`: no name of its own, its identifier is its type
			w.add("embed", nameAfter(f, ts[0], tID), ts[0], f.GetStop(), own, w.sig(ts[0], f.GetStop()), nil)
			continue
		}
		id := first(f, tID)
		w.add("field", id, id, f.GetStop(), own, w.sig(id, f.GetStop()), nil)
	}
}

func (w *walker) enum(n antlr.ParserRuleContext) {
	kw := first(n, cbgrammar.CodebookParserENUM)
	name := nameAfter(n, kw, tID)
	if name == nil {
		return
	}
	w.add("enum", name, kw, n.GetStop(), nil, "", nil)
	for _, l := range w.rulesOf(n, "enum_elements") {
		for _, e := range w.rulesOf(l, "enum_element") {
			id := first(e, tID)
			w.add("element", id, id, e.GetStop(), []string{ident(name)}, w.sig(id, e.GetStop()), nil)
		}
	}
}

func (w *walker) bits(n antlr.ParserRuleContext) {
	kw := first(n, cbgrammar.CodebookParserBITS)
	name := nameAfter(n, kw, tID)
	if name == nil {
		return
	}
	w.add("bits", name, kw, n.GetStop(), nil, "", nil)
	for _, l := range w.rulesOf(n, "bits_elements") {
		ts := tokens(l)
		for i, t := range ts {
			if t.GetTokenType() == tID && i+2 < len(ts) {
				w.add("element", t, t, ts[i+2], []string{ident(name)}, w.sig(t, ts[i+2]), nil)
			}
		}
	}
}

// message lists a Protocol, Request, Response or Notificaiton, its
// parameters and, for a request, the fields of its answer. Its own name
// is the identifier before its [cmdid] or, with none, before its
// parenthesis; one before that is a header, kept as a position pair on
// the message and its members. The signature is the whole declaration,
// the answer included.
func (w *walker) message(n antlr.ParserRuleContext) {
	kw := first(n, cbgrammar.CodebookParserPROTOCOL, cbgrammar.CodebookParserREQUEST,
		cbgrammar.CodebookParserRESPONSE, cbgrammar.CodebookParserNOTIFICATION)
	if kw == nil {
		return
	}
	var name, header antlr.Token
	seen := false
	for _, t := range tokens(n) {
		if t == kw {
			seen = true
			continue
		}
		if !seen {
			continue
		}
		if ty := t.GetTokenType(); ty == cbgrammar.CodebookParserRBB || ty == cbgrammar.CodebookParserPRB {
			break
		}
		header, name = name, t
	}
	if name == nil || name.GetTokenType() != tID {
		return
	}
	if header != nil && header.GetTokenType() != tID {
		header = nil
	}
	var base []entry.Position
	if header != nil {
		base = []entry.Position{{Name: "header", Value: ident(header)}}
	}
	own := []string{ident(name)}
	w.add(strings.ToLower(kw.GetText()), name, kw, n.GetStop(), nil, w.sig(kw, n.GetStop()), base)
	w.params(n, "param", own, base)
	for _, t := range w.rulesOf(n, "then_response") {
		for i, b := range w.rulesOf(t, "response_body") {
			answer := append(append([]entry.Position{}, base...), entry.Position{Name: "answer", Value: strconv.Itoa(i + 1)})
			w.params(b, "result", own, answer)
		}
	}
}

// params lists the parameters of n's param_list as members of kind, each
// carrying pairs.
func (w *walker) params(n antlr.ParserRuleContext, kind string, own []string, pairs []entry.Position) {
	for _, l := range w.rulesOf(n, "param_list") {
		for _, ps := range w.rulesOf(l, "params") {
			for _, p := range w.rulesOf(ps, "param") {
				id := first(p, tID)
				w.add(kind, id, id, p.GetStop(), own, w.sig(id, p.GetStop()), pairs)
			}
		}
	}
}

// sig is the source from one token to another, spacing normalised;
// "" when either is missing.
func (w *walker) sig(from, to antlr.Token) string {
	if from == nil || to == nil {
		return ""
	}
	return w.text(from, to)
}

// header lists a RequestHeader, an InternalRequestHeader or a
// ResponseHeader and its fields; the response header a request header
// names after its arrow is listed with its own fields.
func (w *walker) header(n antlr.ParserRuleContext) {
	kw := first(n, cbgrammar.CodebookParserREQUEST_HEADER, cbgrammar.CodebookParserINTERNAL_REQUEST_HEADER,
		cbgrammar.CodebookParserRESPONSE_HEADER)
	if kw == nil {
		return
	}
	kind := strings.ToLower(kw.GetText())
	if kw.GetTokenType() != cbgrammar.CodebookParserRESPONSE_HEADER {
		name := nameAfter(n, kw, tID)
		if name != nil {
			end := first(n, cbgrammar.CodebookParserBRE)
			if end == nil {
				end = n.GetStop()
			}
			w.add(kind, name, kw, end, nil, "", nil)
			for _, l := range w.rulesOf(n, "type_def_list") {
				w.fields(l, []string{ident(name)})
			}
		}
	}
	for _, b := range w.rulesOf(n, "response_header_def_body") {
		name := first(b, tID)
		if name == nil {
			continue
		}
		from := b.GetStart()
		if kw.GetTokenType() == cbgrammar.CodebookParserRESPONSE_HEADER {
			from = kw
		}
		w.add("responseheader", name, from, b.GetStop(), nil, "", nil)
		for _, l := range w.rulesOf(b, "type_def_list") {
			w.fields(l, []string{ident(name)})
		}
	}
}
