// Package tsgrammar is giraffe's derived TypeScript grammar, compiled by
// cgo: the generated parsers for the TypeScript and TSX dialects and
// upstream's external scanner. Every file here except this one is
// written by ../grammar/regenerate.sh from the grammar's three layers;
// none is edited by hand (generated_test.go checks).
package tsgrammar

// #cgo CFLAGS: -std=c11 -fPIC
// typedef struct TSLanguage TSLanguage;
// const TSLanguage *tree_sitter_giraffe_typescript(void);
// const TSLanguage *tree_sitter_giraffe_tsx(void);
import "C"

import (
	"unsafe"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// TypeScript is the derived grammar's TypeScript dialect (.ts, .mts,
// .cts, .d.ts).
func TypeScript() *sitter.Language {
	return sitter.NewLanguage(unsafe.Pointer(C.tree_sitter_giraffe_typescript()))
}

// TSX is the derived grammar's TSX dialect (.tsx).
func TSX() *sitter.Language {
	return sitter.NewLanguage(unsafe.Pointer(C.tree_sitter_giraffe_tsx()))
}
