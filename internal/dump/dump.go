// Package dump writes everything giraffe knows about a tree as one
// fact per line: the repository's parse (tree-sitter, go/parser, and
// ANTLR for Codebook) as a ctags-like list, fixed tab-separated columns
// the same for every language, to grep, cut, join or diff.
package dump

import (
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/lang/golang"
	"github.com/sopranoworks/giraffe/internal/query"
)

// Columns are the dump's columns, in order; Header is the file's first
// line naming them.
var Columns = []string{"fact", "path", "line", "end", "lang", "kind", "owner", "name", "access", "exported",
	"params", "signature", "via", "test", "project", "position", "size", "decls", "text", "doc", "read", "typed", "body", "blob"}

// colRead and colDecls are the read and decls columns' indexes.
const (
	colDecls = 17
	colRead  = 20
	colBlob  = 23
)

// Header is the dump's first line: "# " and the column names.
var Header = "# " + strings.Join(Columns, "\t") + "\n"

// What the read column of a file line says: whether a
// language module read the file's declarations, and if not, why.
const (
	// ReadParsed: a language module read its declarations.
	ReadParsed = "parsed"
	// ReadUnparsed: giraffe has no parser for it, or its parser could
	// not read it; only the file itself is listed.
	ReadUnparsed = "unparsed"
	// ReadExcluded: a path rule left it out — giraffe's default list,
	// .giraffe/exclude or .gitignore.
	ReadExcluded = "excluded"
	// ReadBinary: giraffe never reads a file of its extension (an
	// archive, image or compiled file, or an extensionless file).
	ReadBinary = "binary"
	// ReadSubmodule: a submodule; its files are another repository's.
	ReadSubmodule = "submodule"
	// ReadLink: a symbolic link, which has no content of its own; counted
	// with the excluded files.
	ReadLink = "link"
)

// Tree is what Write needs to say which files it read: the languages a
// module parses, and every file of the tree with, for one giraffe kept
// no entry for, why. Files nil lists only the files giraffe kept.
type Tree struct {
	Parsers map[string]bool
	Files   []TreeFile
	// Blob is a file's git blob id: the blob column of
	// a file line giraffe kept an entry for; nil or "" leaves it empty.
	Blob func(path string) string
	// Project is any path's project: the project column
	// of a file line giraffe did not read; nil leaves it empty.
	Project func(path string) string
}

// TreeFile is one file of the tree: its path, its size, and for a file
// giraffe kept no entry for, ReadExcluded, ReadBinary or ReadSubmodule.
type TreeFile struct {
	Path string
	Size int64
	Why  string
	// Blob is its git blob id — a submodule's commit id —, "" when it
	// has no content to name.
	Blob string
}

// Summary is what Write wrote: the lines, and the files it did not
// parse, counted under the path filter alone so that --lang and --kind
// do not hide them.
type Summary struct {
	Lines int
	// NotParsed counts the unparsed files by extension ("" for none).
	NotParsed                    map[string]int
	Excluded, Binary, Submodules int
	// SyntaxErrors counts, by extension, the syntax errors the parser
	// of a file it did read reported, and the files they were in.
	SyntaxErrors map[string]SyntaxErrors
}

// SyntaxErrors is the syntax errors of the files of one extension.
type SyntaxErrors struct{ Errors, Files int }

// Filter keeps the lines whose lang and kind columns equal Lang and
// Kind and whose path starts with Path; an empty field keeps every line.
type Filter struct {
	Lang, Path, Kind string
}

// Facts kinds, in the order a file's facts at one line are written.
const (
	factFile = "file"
	factDecl = "decl"
	factImpl = "impl"
	factCall = "call"
	factUse  = "use"
)

var factRank = map[string]int{factFile: 0, factDecl: 1, factImpl: 2, factCall: 3, factUse: 4}

// row is one line before it is written, with what it sorts by.
type row struct {
	path string
	line int
	rank int
	text string
}

// Write writes the header and one line per fact — every entry, every
// call and use, every implementation giraffe can tell — kept by f, in
// an order that depends on the facts alone: by path, line, fact, then
// the line's own text. read returns a file's content, for a Go
// interface's methods; nil skips Go's implementations.
//
// Every file of t.Files giraffe kept no entry for gets a file line too,
// with lang empty and the read column saying why, so that the file
// lines are the whole tree.
func Write(w io.Writer, entries []entry.Entry, calls []entry.Call, read func(path string) ([]byte, error), f Filter, t Tree) (sum Summary, err error) {
	sum.NotParsed = map[string]int{}
	sum.SyntaxErrors = map[string]SyntaxErrors{}
	langOf, projectOf := map[string]string{}, map[string]string{}
	for _, e := range entries {
		if e.Kind == entry.KindFile {
			langOf[e.Path] = e.Lang
			projectOf[e.Path] = e.Project
		}
	}
	readOf := func(e entry.Entry) string {
		if t.Parsers[e.Lang] {
			return ReadParsed
		}
		return ReadUnparsed
	}
	for p, l := range langOf {
		if !strings.HasPrefix(p, f.Path) {
			continue
		}
		if !t.Parsers[l] {
			sum.NotParsed[path.Ext(p)]++
		}
	}
	for _, e := range entries {
		if e.Kind == entry.KindFile && e.SyntaxErrors > 0 && strings.HasPrefix(e.Path, f.Path) {
			c := sum.SyntaxErrors[path.Ext(e.Path)]
			c.Errors += e.SyntaxErrors
			c.Files++
			sum.SyntaxErrors[path.Ext(e.Path)] = c
		}
	}
	var rows []row
	add := func(path string, line int, fact string, cols []string) {
		r := strings.Join(cols, "\t")
		if (f.Lang != "" && cols[4] != f.Lang) || (f.Kind != "" && cols[5] != f.Kind) || !strings.HasPrefix(path, f.Path) {
			return
		}
		rows = append(rows, row{path, line, factRank[fact], r})
	}
	for _, e := range entries {
		fact := factDecl
		if e.Kind == entry.KindFile {
			fact = factFile
		}
		cols := declColumns(fact, e)
		if fact == factFile {
			if t.Blob != nil {
				cols[colBlob] = t.Blob(e.Path)
			}
			cols[colRead] = readOf(e)
			if cols[colRead] == ReadParsed && cols[colDecls] == "" {
				cols[colDecls] = "0" // parsed, and no declaration in it
			}
		}
		add(e.Path, e.Line, fact, cols)
		for _, p := range e.Extends {
			add(e.Path, e.Line, factImpl, implColumns(e, p, ""))
		}
	}
	for _, c := range calls {
		fact := factCall
		if c.Use {
			fact = factUse
		}
		add(c.Path, c.Line, fact, []string{fact, c.Path, num(c.Line), "", langOf[c.Path], "", clean(c.In), clean(c.Name),
			"", "", "", "", clean(c.Via), flag(c.Test), clean(projectOf[c.Path]), "", "", "", clean(c.Text), "", "", "", "", ""})
	}
	for _, tf := range t.Files {
		if _, kept := langOf[tf.Path]; kept || !strings.HasPrefix(tf.Path, f.Path) {
			continue
		}
		switch tf.Why {
		case ReadSubmodule:
			sum.Submodules++
		case ReadBinary:
			sum.Binary++
		default:
			if tf.Why == "" {
				tf.Why = ReadExcluded
			}
			sum.Excluded++
		}
		e := entry.FileEntry(tf.Path, "", "")
		project := ""
		if t.Project != nil {
			project = t.Project(tf.Path)
		}
		// not read: no language, so no language's test convention — 0,
		// as for a file read and not parsed
		cols := []string{factFile, tf.Path, "", "", "", e.Kind, "", clean(e.Name), "", "", "", "", "", flag(false), clean(project), "",
			strconv.FormatInt(tf.Size, 10), "", "", "", tf.Why, "", "", tf.Blob}
		add(tf.Path, 0, factFile, cols)
	}
	if read != nil {
		for _, im := range goImplementations(entries, read) {
			add(im.typ.Path, im.typ.Line, factImpl, implColumns(im.typ, im.iface.Name, im.iface.Path+":"+num(im.iface.Line)))
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.path != b.path {
			return a.path < b.path
		}
		if a.line != b.line {
			return a.line < b.line
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.text < b.text
	})
	var buf strings.Builder
	buf.WriteString(Header)
	for i, r := range rows {
		buf.WriteString(r.text)
		buf.WriteByte('\n')
		if buf.Len() > 1<<20 || i == len(rows)-1 {
			if _, err := io.WriteString(w, buf.String()); err != nil {
				return sum, err
			}
			buf.Reset()
		}
	}
	if len(rows) == 0 {
		if _, err := io.WriteString(w, buf.String()); err != nil {
			return sum, err
		}
	}
	sum.Lines = len(rows)
	return sum, nil
}

// NotParsedLine is the printed line's account of what the dump did not
// read: the unparsed files by extension, most first, then the files
// excluded and the submodules — "not parsed: none" when there are none.
func (s Summary) NotParsedLine() string {
	type kv struct {
		ext string
		n   int
	}
	var exts []kv
	for e, n := range s.NotParsed {
		exts = append(exts, kv{e, n})
	}
	sort.Slice(exts, func(i, j int) bool {
		if exts[i].n != exts[j].n {
			return exts[i].n > exts[j].n
		}
		return exts[i].ext < exts[j].ext
	})
	var parts []string
	for _, e := range exts {
		name := e.ext
		if name == "" {
			name = "(no extension)"
		}
		parts = append(parts, strconv.Itoa(e.n)+" "+name)
	}
	if s.Submodules > 0 {
		parts = append(parts, plural(s.Submodules, "submodule"))
	}
	line := "not parsed: none"
	if len(parts) > 0 {
		line = "not parsed: " + strings.Join(parts, ", ")
	}
	line += "\texcluded: " + strconv.Itoa(s.Excluded+s.Binary)
	if s.Binary > 0 {
		line += " (" + strconv.Itoa(s.Excluded) + " by a path rule, " + strconv.Itoa(s.Binary) + " binary)"
	}
	return line + s.syntaxErrorsLine()
}

// syntaxErrorsLine is the files read with syntax errors, by extension,
// most errors first: "\tsyntax errors: 2 in 1 .cb" is two errors in one
// .cb file. Empty when there were none.
func (s Summary) syntaxErrorsLine() string {
	var exts []string
	for e := range s.SyntaxErrors {
		exts = append(exts, e)
	}
	sort.Slice(exts, func(i, j int) bool {
		a, b := s.SyntaxErrors[exts[i]], s.SyntaxErrors[exts[j]]
		if a.Errors != b.Errors {
			return a.Errors > b.Errors
		}
		return exts[i] < exts[j]
	})
	var parts []string
	for _, e := range exts {
		c := s.SyntaxErrors[e]
		parts = append(parts, strconv.Itoa(c.Errors)+" in "+strconv.Itoa(c.Files)+" "+e)
	}
	if len(parts) == 0 {
		return ""
	}
	return "\tsyntax errors: " + strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// declColumns is a file's or a declaration's line.
func declColumns(fact string, e entry.Entry) []string {
	size, decls := "", ""
	if fact == factFile {
		size, decls = strconv.FormatInt(e.Size, 10), num(e.DeclCount)
	}
	return []string{fact, e.Path, num(e.Line), num(e.EndLine), e.Lang, e.Kind, clean(e.OwnerPath()), clean(e.Name),
		clean(e.Scope), flag(e.Exported), clean(e.Params), clean(e.Signature), "", flag(e.Test), clean(e.Project),
		clean(positions(e.Position)), size, decls, clean(e.LineText), clean(e.DocText), "", e.Typed, e.Body, ""}
}

// implColumns is the line saying that e implements or extends parent,
// declared at where when giraffe knows it.
func implColumns(e entry.Entry, parent, where string) []string {
	self := e.Name
	if o := e.OwnerPath(); o != "" {
		self = o + "." + e.Name
	}
	return []string{factImpl, e.Path, num(e.Line), num(e.EndLine), e.Lang, e.Kind, clean(self), clean(parent),
		"", "", "", "", clean(where), flag(e.Test), clean(e.Project), "", "", "", "", "", "", "", "", ""}
}

// implementation is a Go type whose methods include every method of a
// Go interface (query.MethodSets).
type implementation struct {
	typ, iface entry.Entry
}

func goImplementations(entries []entry.Entry, read func(string) ([]byte, error)) []implementation {
	var ifaces []entry.Entry
	for _, e := range entries {
		if golang.MaybeInterface(e) {
			ifaces = append(ifaces, e)
		}
	}
	if len(ifaces) == 0 {
		return nil
	}
	sets := query.GoMethodSets(func(yield func(entry.Entry) bool) {
		for _, e := range entries {
			if !yield(e) {
				return
			}
		}
	})
	var out []implementation
	for _, i := range ifaces {
		content, err := read(i.Path)
		if err != nil {
			continue
		}
		ms := golang.InterfaceMethods(content, i)
		if len(ms) == 0 {
			continue
		}
		for _, t := range sets.Implementing(ms) {
			out = append(out, implementation{t, i})
		}
	}
	return out
}

func positions(ps []entry.Position) string {
	parts := make([]string, len(ps))
	for i, p := range ps {
		parts[i] = p.Name + "=" + p.Value
	}
	return strings.Join(parts, ";")
}

// clean keeps a value on its line and in its column: a tab becomes a
// space, a carriage return goes, a line break is written \n.
func clean(s string) string {
	if !strings.ContainsAny(s, "\t\r\n") {
		return s
	}
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r", "")
	return strings.ReplaceAll(s, "\n", `\n`)
}

func num(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
