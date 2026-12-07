//go:build giraffe_full

package tsfull

// #cgo CFLAGS: -std=c11 -fPIC
// typedef struct TSLanguage TSLanguage;
// const TSLanguage *tree_sitter_typescript(void);
// const TSLanguage *tree_sitter_tsx(void);
import "C"

import (
	"unsafe"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// TypeScript is the full grammar's TypeScript dialect.
func TypeScript() *sitter.Language {
	return sitter.NewLanguage(unsafe.Pointer(C.tree_sitter_typescript()))
}

// TSX is the full grammar's TSX dialect.
func TSX() *sitter.Language {
	return sitter.NewLanguage(unsafe.Pointer(C.tree_sitter_tsx()))
}
