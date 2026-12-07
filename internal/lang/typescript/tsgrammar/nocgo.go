//go:build !cgo

package tsgrammar

// Without cgo there is no grammar to link: giraffe reads TypeScript with
// tree-sitter, which cgo compiles from C, so building giraffe needs cgo
// and a C compiler (README, Install). Go turns cgo off by itself when it
// finds no C compiler; this name, undefined, is what the build then
// reports.
var _ = giraffe_needs_cgo_and_a_C_compiler_see_README_Install
