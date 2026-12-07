package typescript

import (
	"strings"
)

// Signature, Params and Extends in TypeScript, by the
// rule the Scala module uses: the declaration up to its body, from its
// tokens, comments and decorators dropped, spacing normalised — so two
// revisions compare equal when only the layout changed.
//
//   - function, method, accessor, signature: modifiers, name, type
//     parameters, parameters (with their defaults) and return type;
//   - class, interface, enum, namespace, module: the header, with type
//     parameters and heritage, to the body;
//   - type alias: whole, its value being the type;
//   - variable, field, property: the kind (`const`, `let`, `var`) or the
//     modifiers, the name and its type, never the initializer, which Body
//     hashes; an enum member: its name.
//
// Params is the parameter types, one parenthesised list, whitespace
// removed: a rest parameter's type written `...T`, an untyped parameter
// empty. Extends is a class's `extends` and `implements` types and an
// interface's `extends` types, each as Signature writes a type.

// leafTokens is the code tokens of the nodes, in order: comments and
// decorators left out, a string or template literal one token, members
// of a type literal separated by ";" whether a line end or a ";" did,
// and a "," or ";" before a closing bracket dropped.
func (w *walker) leafTokens(nodes []int32) []string {
	t := w.t
	var toks []tok
	var walk func(n int32)
	walk = func(n int32) {
		nd := t.nodes[n]
		if isComment(nd.kind) || nd.kind == "decorator" {
			return
		}
		if len(nd.children) == 0 || nd.kind == "string" || nd.kind == "template_string" || nd.kind == "regex" {
			if nd.end > nd.start {
				toks = append(toks, tok{t.text(n), uint32(nd.start), uint32(nd.end)})
			}
			return
		}
		for _, c := range nd.children {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	var out, stack []string
	for i, tk := range toks {
		switch tk.s {
		case ")", "]", "}", ">":
			for len(out) > 0 && (out[len(out)-1] == "," || out[len(out)-1] == ";") {
				out = out[:len(out)-1]
			}
		}
		if i > 0 && len(stack) > 0 && stack[len(stack)-1] == "{" && len(out) > 0 && !noSeparatorAfter[out[len(out)-1]] &&
			strings.ContainsRune(string(t.src[toks[i-1].end:tk.start]), '\n') && startsMember(toks, i) {
			out = append(out, ";") // a member a line end alone separates
		}
		switch tk.s {
		case "(", "[", "{", "<":
			stack = append(stack, tk.s)
		case ")", "]", "}", ">":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
		out = append(out, tk.s)
	}
	return out
}

// noSeparatorAfter are the tokens a member cannot end with.
var noSeparatorAfter = map[string]bool{"{": true, ";": true, ",": true, "|": true, "&": true, ":": true, "=>": true,
	"=": true, "(": true, "[": true, "<": true, "?": true, ".": true}

// tok is a leaf token and where it is in the source.
type tok struct {
	s          string
	start, end uint32
}

// startsMember tells whether toks[i] begins a member of a type literal:
// a name or a string (after `readonly`, if so) followed by `:`, `?`, `(`
// or `<`, or an index signature's `[`.
func startsMember(toks []tok, i int) bool {
	at := func(j int) string {
		if j < len(toks) {
			return toks[j].s
		}
		return ""
	}
	if at(i) == "[" || at(i) == "(" || at(i) == "<" {
		return true // an index, call or generic call signature
	}
	if at(i) == "readonly" && at(i+1) != ":" && at(i+1) != "?" {
		i++
	}
	if c := at(i); c == "" || !isTSWord(c) && c[0] != '\'' && c[0] != '"' {
		return false
	}
	switch at(i + 1) {
	case ":", "?", "(", "<":
		return true
	}
	return false
}

// signature is n's signature: its children up to the first one held
// under body (or, for a value, under value), with kw first when set.
func (w *walker) signature(n int32, kw string) string {
	t := w.t
	stop := map[string]bool{"body": true}
	switch t.nodes[n].kind {
	case "variable_declarator", "public_field_definition", "property_signature", "enum_assignment":
		stop["value"] = true
	}
	var head []int32
	for _, c := range t.nodes[n].children {
		if stop[t.nodes[c].field] {
			break
		}
		head = append(head, c)
	}
	toks := w.leafTokens(head)
	for len(toks) > 0 && (toks[len(toks)-1] == "=" || toks[len(toks)-1] == ";" || toks[len(toks)-1] == ",") {
		toks = toks[:len(toks)-1]
	}
	if kw != "" {
		toks = append([]string{kw}, toks...)
	}
	return joinTS(toks)
}

// params is n's parameter types.
func (w *walker) params(n int32) string {
	t := w.t
	ps := t.child(n, "parameters")
	if ps < 0 {
		return ""
	}
	var types []string
	cur, rest, open := "", false, false
	flush := func() {
		if open {
			if rest {
				cur = "..." + cur
			}
			types = append(types, cur)
		}
		cur, rest, open = "", false, false
	}
	for _, c := range t.nodes[ps].children {
		nd := t.nodes[c]
		switch {
		case nd.kind == "(" || nd.kind == ")" || isComment(nd.kind) || nd.kind == "decorator":
		case nd.kind == ",":
			flush()
		case nd.kind == "...":
			rest, open = true, true
		case nd.kind == "type_annotation":
			toks := w.leafTokens(nd.children)
			if len(toks) > 0 && toks[0] == ":" {
				toks = toks[1:]
			}
			cur, open = strings.Join(toks, ""), true
		default:
			open = true
		}
	}
	flush()
	return "(" + strings.Join(types, ",") + ")"
}

// heritage is the types n's extends and implements clauses name.
func (w *walker) heritage(n int32) []string {
	t := w.t
	var toks []string
	for _, c := range t.nodes[n].children {
		switch t.nodes[c].kind {
		case "class_heritage", "extends_type_clause", "extends_clause", "implements_clause":
			toks = append(toks, w.leafTokens([]int32{c})...)
		}
	}
	var out []string
	var cur []string
	depth := 0
	flush := func() {
		if len(cur) > 0 {
			out = append(out, joinTS(cur))
		}
		cur = nil
	}
	for _, tk := range toks {
		switch {
		case depth == 0 && (tk == "extends" || tk == "implements" || tk == ","):
			flush()
			continue
		case tk == "<" || tk == "(" || tk == "[" || tk == "{":
			depth++
		case tk == ">" || tk == ")" || tk == "]" || tk == "}":
			depth--
		}
		cur = append(cur, tk)
	}
	flush()
	return out
}

// joinTS joins TypeScript tokens in one spacing that depends on the
// tokens alone.
func joinTS(toks []string) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 && tsSpace(toks[i-1], t) {
			b.WriteByte(' ')
		}
		b.WriteString(t)
	}
	return b.String()
}

func tsSpace(prev, cur string) bool {
	switch prev {
	case "(", "[", ".", "?.", "...", "<", "@", "!":
		return false
	}
	switch cur {
	case ")", "]", ",", ".", "?.", ";", ":", "?", ">", "!":
		return false
	case "(", "[", "<":
		return !(isTSWord(prev) && !tsKeywords[prev] || prev == ")" || prev == "]" || prev == ">")
	}
	if prev == "?" && cur == ":" {
		return false
	}
	return true
}

func isTSWord(s string) bool {
	c := s[len(s)-1]
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// tsKeywords are the words a following parenthesis, bracket or angle
// does not apply to.
var tsKeywords = map[string]bool{"function": false, "extends": true, "implements": true, "keyof": true, "typeof": true,
	"in": true, "of": true, "is": true, "as": true, "new": true, "return": true, "readonly": true, "infer": true}
