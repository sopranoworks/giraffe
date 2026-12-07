package typescript

import (
	"sort"
	"strings"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// reserved are the words a name-shaped token can be that never name
// anything a call reaches: JavaScript's reserved words and the
// TypeScript keywords that stand before a parenthesis (`if (`,
// `typeof (`, `super(`, `import(`). A call of one is not a call site.
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`break case catch class const continue debugger default delete do else
		enum export extends false finally for function if import in instanceof new null return super switch
		this throw true try typeof var void while with yield let static implements interface package private
		protected public await async of satisfies as is keyof infer asserts declare readonly abstract override
		accessor get set constructor unique type namespace module require global symbol any unknown never
		object string number boolean bigint undefined`) {
		reserved[w] = true
	}
}

// nonCode are the leaf kinds whose text is not code: comments, the
// insides of strings, templates and regular expressions, JSX text.
var nonCode = map[string]bool{
	"comment": true, "html_comment": true, "string_fragment": true, "escape_sequence": true,
	"regex_pattern": true, "regex_flags": true, "jsx_text": true, "html_character_reference": true,
	"hash_bang_line": true, "unescaped_double_string_fragment": true, "unescaped_single_string_fragment": true,
	"unescaped_double_jsx_string_fragment": true, "unescaped_single_jsx_string_fragment": true,
	"number": true, "\"": true, "'": true, "`": true,
}

// callSites reads every call site in the file from its tokens alone (grammar/README.md): a name followed by `(` — through
// `?.` and a balanced `<…>` — is a call of that name, unless the
// parenthesis it opens is a parameter list (`name(…) {`, `name(…): T {`
// in a class or object body, `function name(`). A name after `.` or
// `?.` that is not called is not recorded: such uses would be close to half
// of all sites. Via is the name the
// member hangs off: the identifier before the dot, or what was called
// or indexed to give it. In is the innermost declaration with a body
// the site is inside (span).
func (w *walker) callSites() []entry.Call {
	t := w.t
	var toks []int32
	for _, l := range t.leaves {
		if !nonCode[t.nodes[l].kind] {
			toks = append(toks, l)
		}
	}
	text := func(i int) string {
		if i < 0 || i >= len(toks) {
			return ""
		}
		n := t.nodes[toks[i]]
		return string(t.src[n.start:n.end])
	}
	type site struct {
		name string
		line int
	}
	seen := make(map[site]bool)
	var calls []entry.Call
	for i := range toks {
		name := text(i)
		if !isName(name) || reserved[name] {
			continue
		}
		prev := text(i - 1)
		dotted := prev == "." || prev == "?."
		j := i + 1
		if text(j) == "?." {
			j++
		}
		if text(j) == "<" {
			j = skipAngles(text, j)
		}
		called := j > 0 && text(j) == "("
		if called && !dotted {
			switch prev {
			case "function", "*":
				called = false
			}
		}
		if called && isParameterList(text, j, prev) {
			called = false
		}
		if !called {
			continue
		}
		line := int(t.nodes[toks[i]].row) + 1
		at := site{name, line}
		if seen[at] {
			continue
		}
		seen[at] = true
		via := ""
		if dotted {
			via = qualifier(text, i-2)
		}
		calls = append(calls, entry.Call{
			Path: w.path, Name: name, Line: line, Via: via, Test: w.test,
			Text: lineText(w.lines, line), In: w.enclosing(line),
		})
	}
	sort.SliceStable(calls, func(a, b int) bool {
		if calls[a].Line != calls[b].Line {
			return calls[a].Line < calls[b].Line
		}
		return calls[a].Name < calls[b].Name
	})
	return calls
}

// skipAngles returns the index after the `>` that closes the `<` at j,
// counting `>>` and `>>>` as two and three, or -1 when the angle
// brackets do not close as type arguments would within a short run.
func skipAngles(text func(int) string, j int) int {
	depth := 0
	for k := j; k < j+64; k++ {
		switch s := text(k); s {
		case "<":
			depth++
		case ">", ">>", ">>>":
			depth -= len(s)
			if depth == 0 {
				return k + 1
			}
			if depth < 0 {
				return -1
			}
		case "", ";", "&&", "||":
			return -1
		}
	}
	return -1
}

// isParameterList reports whether the `(` at j opens a parameter list
// rather than arguments: its `)` is followed by a body `{`, or by a
// return type `:` where the name begins a member (prev is a brace,
// separator or modifier, not an operand's context).
func isParameterList(text func(int) string, j int, prev string) bool {
	depth := 0
	k := j
	for ; ; k++ {
		s := text(k)
		if s == "" {
			return false
		}
		if s == "(" {
			depth++
		} else if s == ")" {
			depth--
			if depth == 0 {
				break
			}
		}
	}
	switch text(k + 1) {
	case "{":
		return true
	case ":":
		switch prev {
		case "{", "}", ";", ",", "", "*", "get", "set", "async", "static", "public", "private", "protected",
			"readonly", "override", "abstract", "accessor", "declare":
			return true
		}
	}
	return false
}

// qualifier is the name a member access at k (the token before the
// dot) gives as its Via: an identifier's name, or for a call or index
// result the name before its parentheses or brackets.
func qualifier(text func(int) string, k int) string {
	for range 8 {
		s := text(k)
		switch {
		case s == "!":
			k--
		case s == ")" || s == "]":
			open, close := "(", ")"
			if s == "]" {
				open, close = "[", "]"
			}
			depth := 0
			for ; k >= 0; k-- {
				if x := text(k); x == close {
					depth++
				} else if x == open {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			k--
			if x := text(k); x == ">" || x == ">>" || x == ">>>" { // a generic call's type arguments
				for d := 0; k >= 0; k-- {
					if x := text(k); x == ">" || x == ">>" || x == ">>>" {
						d += len(x)
					} else if x == "<" {
						d--
						if d == 0 {
							k--
							break
						}
					}
				}
			}
		case isName(s):
			return s
		default:
			return ""
		}
	}
	return ""
}

// isName reports whether s is shaped like a JavaScript identifier (a
// private name's `#` allowed).
func isName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_' || r == '$' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127:
		case r >= '0' && r <= '9' && i > 0:
		case r == '#' && i == 0 && len(s) > 1:
		default:
			return false
		}
	}
	return true
}

// enclosing is the innermost span containing line.
func (w *walker) enclosing(line int) string {
	in, width := "", -1
	for _, s := range w.spans {
		if line >= s.from && line <= s.upto && (width < 0 || s.upto-s.from < width) {
			in, width = s.in, s.upto-s.from
		}
	}
	return in
}

func lineText(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[line-1])
}
