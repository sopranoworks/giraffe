package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// MaybeInterface reports whether e may be a Go interface type: a type
// whose own line says interface. InterfaceMethods decides.
func MaybeInterface(e entry.Entry) bool {
	return e.Kind == "type" && e.Lang == langName && strings.Contains(e.LineText, "interface")
}

// InterfaceMethods is the names of the methods the Go interface e
// declares itself, read from e's own lines of content, the file e is
// in; nil when they do not parse as one. An embedded interface's
// methods are not followed.
func InterfaceMethods(content []byte, e entry.Entry) []string {
	lines := strings.Split(string(content), "\n")
	if e.Line < 1 || e.EndLine > len(lines) || e.EndLine < e.Line {
		return nil
	}
	src := "package p\n" + strings.Join(lines[e.Line-1:e.EndLine], "\n")
	f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	var names []string
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok || ts.Name.Name != e.Name {
			return true
		}
		if it, ok := ts.Type.(*ast.InterfaceType); ok {
			for _, m := range it.Methods.List {
				for _, id := range m.Names {
					names = append(names, id.Name)
				}
			}
		}
		return false
	})
	return names
}
