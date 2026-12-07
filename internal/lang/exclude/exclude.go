// Package exclude is the chain's first module: every
// file is offered to it before anything else, and it claims — answers
// handled=true, produces no entries — every extension and extensionless
// shape that should never be indexed at all. Nothing downstream, not
// even the generic module, ever sees a file this module claims — unless
// the operator has said otherwise (below).
//
// This is the same chain-of-responsibility structure
// already established and justified against design-review's
// (order is load-bearing: this module must run first,
// and a module can genuinely decline). Adding this module does not
// reopen that choice; it is one more member of an already-justified
// chain.
package exclude

import (
	"path"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// deniedExtensions are binary, compiled and archive formats excluded
// from indexing by default — moved here from scanner.deniedExtensions
// ("the scanner stops knowing about extensions
// entirely"). The extension already declares the type, so a deny list
// is enough: no content is ever read to decide.
var deniedExtensions = []string{
	".png", ".jpg", ".jpeg", ".gif", ".ico", ".bmp", ".webp",
	".o", ".out", ".so", ".a", ".dylib", ".dll", ".exe", ".class", ".pyc", ".wasm",
	".zip", ".tar", ".gz", ".bz2", ".xz", ".jar", ".war", ".pdf",
	".woff", ".woff2", ".ttf", ".eot", ".mp3", ".mp4", ".mov",
}

// knownExtensionless are extensionless files worth indexing by name —
// moved here from scanner.knownExtensionless ("the
// same shape — a module's knowledge about which files it claims"; kept
// beside deniedExtensions rather than split across two modules, since
// both answer the same question, "should this module claim the file",
// from the name alone). An extensionless file not on this list is
// claimed (excluded): it has exactly the shape of a compiled binary,
// and defaulting to include is the dangerous direction.
var knownExtensionless = []string{
	"Makefile", "Dockerfile", "CMakeLists.txt", "LICENSE", "README",
	"Rakefile", "Gemfile", "Procfile", "Vagrantfile",
}

// Extract claims f — decided from f.Path alone, so f.Content is never
// called — when its extension or extensionless shape marks it as
// something that should never be indexed. handled=true with no entries
// means exactly that: f is excluded, and since
// nothing here ever calls f.Content, an excluded file is never read
// either. handled=false means this module has no opinion; the chain
// continues.
//
// An operator assignment for f's own extension (assignments, from
// LoadExtensions' own "ext:<x>" or "ext:<x> lang:<y>" lines — its own
// file since , .giraffe/exclude before it
// ) always wins over the deny list (
// "a project that wants a .png indexed by name must be able to say
// so") — checked first, by presence in the map, not by whether its
// value is non-empty: an assignment can say "index this" with no
// language claim at all (lang is absent when
// unknown by design, , and an index-only assignment must not
// be forced to invent one), which the map represents as the key
// present with an empty value, not the key absent. Answered
// handled=false so a later module, in practice file.Extract, still
// produces a labelled (or deliberately unlabelled) entry for it. This
// is the same assignments map file.Extract already reads to label
// Lang; no new coupling to scanner.Pattern is introduced to get it.
func Extract(f scanner.File, project string, assignments map[string]string) (entries []entry.Entry, calls []entry.Call, handled bool, err error) {
	if _, indexed := assignments[path.Ext(f.Path)]; indexed {
		return nil, nil, false, nil
	}
	if excluded(f.Path) {
		return nil, nil, true, nil
	}
	return nil, nil, false, nil
}

// Denied reports whether giraffe never reads the file at p by its
// name alone — the deny list, or an extensionless name not on the known
// list — unless assignments index its extension (the
// dump says which files were left out this way).
func Denied(p string, assignments map[string]string) bool {
	if _, indexed := assignments[path.Ext(p)]; indexed {
		return false
	}
	return excluded(p)
}

func excluded(p string) bool {
	base := path.Base(p)
	ext := path.Ext(p)
	if ext == "" {
		for _, n := range knownExtensionless {
			if base == n {
				return false
			}
		}
		return true // shape of a compiled binary; defaulting to include is the dangerous direction
	}
	for _, d := range deniedExtensions {
		if ext == d {
			return true
		}
	}
	return false
}
