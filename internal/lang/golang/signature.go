package golang

import (
	"go/ast"
	goscanner "go/scanner"
	"go/token"
	"strings"
)

// Signature and Params in Go, by the rule the Scala
// module uses: the declaration up to its body, from its tokens, comments
// dropped, spacing normalised — so two revisions compare equal when only
// the layout changed.
//
//   - func, method: `func (recv) Name[T](params) results`;
//   - struct field: its names, its type and its tag;
//   - var, const: the keyword, the names and the type when one is
//     written (an empty const spec in a group repeats its predecessor's);
//     never the values, which Body hashes;
//   - type: `type T U` and `type T = U` whole, the type expression being
//     the type; a struct type only to its `{` (`type T struct`), its
//     fields being lines of their own; an interface whole, its methods
//     being no lines of their own.
//
// Params is the parameter types of a func or a method, one parenthesised
// list, whitespace removed, a variadic one written `...T`.

// tokensOf is the source of [from, to) as go/scanner reads it, comments
// left out, every semicolon written ";" whether in the source or inserted
// at a line's end, and what only the layout decides dropped: a semicolon
// or a trailing comma before a closing bracket, a semicolon after an
// opening one or at the end.
func tokensOf(fset *token.FileSet, content []byte, from, to token.Pos) []string {
	if !from.IsValid() || !to.IsValid() {
		return nil
	}
	a, b := fset.Position(from).Offset, fset.Position(to).Offset
	if a < 0 || b > len(content) || a >= b {
		return nil
	}
	src := content[a:b]
	var sc goscanner.Scanner
	sc.Init(token.NewFileSet().AddFile("", -1, len(src)), src, nil, 0)
	var out []string
	for {
		_, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.SEMICOLON {
			lit = ";" // in the source or inserted at a line's end: the same separator
		}
		if lit == "" {
			lit = tok.String()
		}
		switch lit {
		case ")", "]", "}":
			// a separator or a trailing comma before a closing bracket
			// is the layout's: `(a int,\n)` is `(a int)`
			for len(out) > 0 && (out[len(out)-1] == ";" || out[len(out)-1] == ",") {
				out = out[:len(out)-1]
			}
		case ";":
			if len(out) == 0 || out[len(out)-1] == ";" || out[len(out)-1] == "{" || out[len(out)-1] == "(" {
				continue
			}
		}
		out = append(out, lit)
	}
	for len(out) > 0 && out[len(out)-1] == ";" {
		out = out[:len(out)-1]
	}
	return out
}

// joinGo joins Go tokens in one spacing that depends on the tokens alone,
// close to gofmt's for a declaration's header.
func joinGo(toks []string) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 && goSpace(toks, i) {
			b.WriteByte(' ')
		}
		b.WriteString(t)
	}
	return b.String()
}

func goSpace(toks []string, i int) bool {
	prev, cur := toks[i-1], toks[i]
	switch prev {
	case "(", "[", ".", "*", "&", "...", "~", "!", "^", "map":
		return false
	case "<-":
		return i > 1 && toks[i-2] == "chan" // chan<- T keeps its space; <-chan T has none
	case "]":
		return cur == "=" || cur == "|" // []T, map[K]V, F[T](…): what the brackets apply to follows
	}
	switch cur {
	case ")", "]", ",", ".", ";", ":":
		return false
	case "(":
		if prev == ")" {
			return true // a parameter list, then the results
		}
		return !(prev == "func" || isGoWord(prev) && !goKeywords[prev])
	case "[":
		if isGoWord(prev) && !goKeywords[prev] {
			// after a name: a slice or array type follows a space
			// (`a []T`, `a [4]T`); type parameters or an index do not
			next := ""
			if i+1 < len(toks) {
				next = toks[i+1]
			}
			return next == "]" || next != "" && next[0] >= '0' && next[0] <= '9'
		}
		return true
	case "{":
		return !(prev == "struct" || prev == "interface")
	case "<-":
		return prev != "chan"
	}
	return true
}

func isGoWord(s string) bool {
	c := s[len(s)-1]
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// goKeywords are the words a following parenthesis or bracket does not
// apply to.
var goKeywords = map[string]bool{"chan": true, "map": true, "return": true, "var": true, "const": true, "type": true, "interface": true, "struct": true}

// funcSignature is a func's or a method's signature.
func funcSignature(fset *token.FileSet, content []byte, d *ast.FuncDecl) string {
	var parts []string
	parts = append(parts, "func")
	if d.Recv != nil {
		parts = append(parts, joinGo(tokensOf(fset, content, d.Recv.Pos(), d.Recv.End())))
	}
	end := d.End()
	if d.Body != nil {
		end = d.Body.Pos()
	}
	rest := tokensOf(fset, content, d.Name.Pos(), end)
	return strings.Join(parts, " ") + " " + joinGo(rest)
}

// funcParams is a func's parameter types.
func funcParams(fset *token.FileSet, content []byte, t *ast.FuncType) string {
	if t == nil || t.Params == nil {
		return ""
	}
	var types []string
	for _, f := range t.Params.List {
		s := strings.Join(tokensOf(fset, content, f.Type.Pos(), f.Type.End()), "")
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for range n {
			types = append(types, s)
		}
	}
	return "(" + strings.Join(types, ",") + ")"
}

// fieldSignature is a struct field's signature: names, type and tag.
func fieldSignature(fset *token.FileSet, content []byte, f *ast.Field) string {
	return joinGo(tokensOf(fset, content, f.Pos(), f.End()))
}

// valueSignature is a var's or a const's: the keyword, the names, and the
// type of from (the spec itself, or the one an empty const spec repeats).
func valueSignature(fset *token.FileSet, content []byte, kw string, s, from *ast.ValueSpec) string {
	toks := []string{kw}
	for i, n := range s.Names {
		if i > 0 {
			toks = append(toks, ",")
		}
		toks = append(toks, n.Name)
	}
	if from.Type != nil {
		toks = append(toks, tokensOf(fset, content, from.Type.Pos(), from.Type.End())...)
	}
	return joinGo(toks)
}

// typeSignature is a type's: whole, except a struct type, which stops at
// its `{`.
func typeSignature(fset *token.FileSet, content []byte, s *ast.TypeSpec) string {
	end := s.End()
	if st, ok := s.Type.(*ast.StructType); ok && st.Fields != nil && st.Fields.Opening.IsValid() {
		end = st.Fields.Opening
	}
	return joinGo(append([]string{"type"}, tokensOf(fset, content, s.Pos(), end)...))
}
