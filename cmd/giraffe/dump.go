package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sopranoworks/giraffe/internal/dump"
	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/index"
	"github.com/sopranoworks/giraffe/internal/lang"
	"github.com/sopranoworks/giraffe/internal/lang/exclude"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// dumpHelp is `giraffe dump --help`: what the dump is and its columns.
const dumpHelp = `giraffe dump [--rev <revision>] [-o <file>] [--lang L] [--path P] [--kind K]

Writes everything giraffe knows about this repository's tree to a file:
the parse as a ctags-like list (tree-sitter; Go: go/parser; Codebook:
ANTLR), one fact per line, tab-separated, to grep, cut, join or diff.
Declarations come only from the files of a language giraffe parses (go,
typescript, scala, codebook); every other file of the tree is still a
file line, its read column saying it was not parsed and why. Prints the
file's path to stdout, and nothing else there, so f=$(giraffe dump) is the file; and to
stderr, tab-separated: its line count, the time taken, the files not
parsed by extension, most first ("not parsed: none" when every file
was), and how many were excluded; then, when a file read had syntax
errors, how many there were by extension ("syntax errors: 2 in 1 .cb").

  --rev R   the tree of git revision R (a tag, branch or commit), read
            from the repository's objects; nothing is checked out.
            Without it, the work tree, as giraffe find sees it.
  -o FILE   where to write; default .giraffe/dump.tsv, or
            .giraffe/dump-<commit>.tsv with --rev (12 hex digits).
  --lang L, --path P, --kind K   only lines whose lang is L, whose path
            starts with P, whose kind is K. Default: every line. The
            printed counts follow --path only.

The first line is "# " and the column names. The order depends only on
the facts (path, line, fact, then the line's text): two dumps of the same
tree are byte-identical. An empty column does not apply to that fact.

  fact       file | decl | impl | call | use
  path       repository-relative path; the file lines are every path of
             the tree
  line, end  decl: its extent (end inclusive; line is the doc comment's
             first line when it has one); impl: the implementing type's
             extent; call, use: the site's line (end empty); file: empty
  lang       go, typescript, scala, codebook (empty for a file no module
             reads)
  kind       decl, impl: the language's own word (func, method, field,
             class, case class, object, trait, interface, def, val, var,
             const, type, property, accessor, member, request, response,
             enum, element, ...)
  owner      decl: the types it is declared in, outermost first, joined
             by "." (Go: the receiver or struct; TypeScript: the class,
             interface, enum or namespace; Codebook: the message, type,
             enum or bit set); empty at top level; call, use:
             the declaration the site is in; impl: the implementing type
  name       decl: its name; call: the name called; use: the name used
             without a call; impl: the type implemented or extended, as
             written
  access     decl: as the language writes it — Scala: public, private,
             protected, with [scope]; Go: exported, package; TypeScript:
             exported, module, public, private, protected; Codebook:
             public
  exported   decl, and file lines of the files giraffe reads: 1 if
             usable from outside its package or module
  params     decl: parameter types, one (…) per parameter list,
             whitespace removed (TypeScript: an untyped parameter empty);
             empty when it has no list
  signature  decl: the declaration up to its body, comments, annotations
             and decorators dropped, spacing normalised: a function's
             parameters and result type, a value's or a field's type when
             written (never its initializer), a type's header with its
             parents; a type alias whole; Go: a struct to its "{", an
             interface whole; a field with its tag
  via        call, use: the name the site is qualified by (a.b.f(): b);
             impl (Go): where the interface is declared, path:line
  test       1 if the file is a test file by its language's convention;
             0 on the file line of a file giraffe did not parse
  project    the project (marker directory) the file belongs to, on every
             line
  position   decl: the language positions, name=value;...
  size       file: bytes
  decls      file: declarations in it (0 for a parsed file with none;
             empty for a file not parsed)
  text       decl: its own source line; call, use: the site's line
  doc        decl: its doc comment, line breaks written \n
  read       file: parsed (its declarations are listed), unparsed (no
             parser for its language, or it could not be read),
             excluded (a path rule: giraffe's default list,
             .giraffe/exclude, .gitignore), binary (a name giraffe never
             reads: archive, image, compiled, extensionless), link,
             submodule (another repository's files)
  typed      decl: written if it states its type (a function's result
             type, a value's type); unwritten if the language let it be
             left out and it was — giraffe does not infer it; empty for a
             kind with no type of its own (class, interface, type, ...)
  body       decl: a hash of its initializer or body, from its tokens:
             layout and comments do not change it; empty when it has
             none. An unwritten type whose body changed may have changed
             with it, and no other column shows it.
  blob       file: the git blob id of the content dumped — with --rev,
             from the revision's tree; in the work tree, of the file's
             current content as git hash-object gives it (no filters), so
             an uncommitted change shows; a link's, of its target; a
             submodule's commit (the one checked out, else the index's);
             empty only for a file whose content cannot be read. Two
             dumps' file lines show which files were added, removed or
             changed, the unparsed ones included.

impl lines: Go, a type whose methods include an interface's (via says
where the interface is); Scala, extends and with; TypeScript, extends
and implements. use lines: Go and Scala; TypeScript records calls
only; Codebook records neither calls nor uses.
`

// dumpOptions are dump's own arguments.
type dumpOptions struct {
	rev    string
	out    string
	filter dump.Filter
	help   bool
}

func parseDumpOptions(args []string) (dumpOptions, error) {
	var o dumpOptions
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--help" || a == "-h" {
			o.help = true
			continue
		}
		var target *string
		switch a {
		case "--rev":
			target = &o.rev
		case "-o":
			target = &o.out
		case "--lang":
			target = &o.filter.Lang
		case "--path":
			target = &o.filter.Path
		case "--kind":
			target = &o.filter.Kind
		default:
			return o, fmt.Errorf("dump: unknown argument %q; giraffe dump --help lists them", a)
		}
		if i+1 >= len(args) {
			return o, fmt.Errorf("dump: %s takes a value; giraffe dump --help lists them", a)
		}
		*target = args[i+1]
		i++
	}
	return o, nil
}

// runDump implements `giraffe dump` for the repository at the working
// directory.
func runDump(ctx context.Context, args []string) int {
	o, err := parseDumpOptions(args)
	if err != nil {
		fail("usage", "giraffe: "+err.Error())
		return 2
	}
	if o.help {
		fmt.Fprint(stdout, dumpHelp)
		return 0
	}
	started := time.Now()
	cwd, err := os.Getwd()
	if err != nil {
		fail("dump", "giraffe: "+err.Error())
		return 1
	}
	root, err := scanner.Root(cwd)
	if err != nil {
		fail("dump", "giraffe: "+err.Error())
		return 1
	}
	exclude, err := index.LoadExclude(root)
	if err != nil {
		fail("dump", "giraffe: "+err.Error())
		return 1
	}
	assignments, err := index.LoadExtensions(root)
	if err != nil {
		fail("dump", "giraffe: "+err.Error())
		return 1
	}
	scope := scanner.Scope{Exclude: exclude, Markers: lang.RegisteredMarkers()}

	var entries []entry.Entry
	var calls []entry.Call
	var read func(string) ([]byte, error)
	defaultOut := filepath.Join(root, ".giraffe", "dump.tsv")
	commit := ""
	if o.rev != "" {
		commit, err = gitOutput(ctx, root, "rev-parse", "--verify", "--end-of-options", o.rev+"^{commit}")
		if err != nil {
			fail("dump", "giraffe: dump --rev "+o.rev+": "+err.Error())
			return 1
		}
		facts, err := index.ExtractRev(ctx, root, commit, scope, assignments)
		if err != nil {
			fail("dump", "giraffe: "+err.Error())
			return 1
		}
		entries, calls = facts.Entries, facts.Calls
		read = func(p string) ([]byte, error) {
			return gitBytes(ctx, root, "cat-file", "blob", commit+":"+p)
		}
		defaultOut = filepath.Join(root, ".giraffe", "dump-"+commit[:12]+".tsv")
	} else {
		store, _, err := index.Refresh(ctx, root, scope, assignments)
		if err != nil {
			fail("dump", "giraffe: "+err.Error())
			return 1
		}
		for e := range store.All() {
			entries = append(entries, e)
		}
		for c := range store.AllCalls() {
			calls = append(calls, c)
		}
		_ = store.Close()
		read = func(p string) ([]byte, error) {
			return os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		}
	}

	out := o.out
	if out == "" {
		out = defaultOut
	}
	if abs, err := filepath.Abs(out); err == nil {
		out = abs
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fail("dump", "giraffe: "+err.Error())
		return 1
	}
	f, err := os.Create(out)
	if err != nil {
		fail("dump", "giraffe: "+err.Error())
		return 1
	}
	w := bufio.NewWriterSize(f, 1<<20)
	tree := dump.Tree{Parsers: lang.Parsers()}
	format := objectFormat(ctx, root)
	if o.rev != "" {
		tree.Files, err = revFiles(ctx, root, commit, assignments)
	} else {
		tree.Files, err = workFiles(ctx, root, assignments, format)
	}
	if err != nil {
		tree.Files = nil // not a git repository, or git failed: only the files giraffe kept are listed
	}
	paths := make([]string, len(tree.Files))
	for i, tf := range tree.Files {
		paths[i] = tf.Path
	}
	tree.Project = scanner.ProjectsOf(paths, scope, filepath.Base(root))
	blobs := make(map[string]string, len(tree.Files))
	for _, tf := range tree.Files {
		blobs[tf.Path] = tf.Blob
	}
	tree.Blob = func(p string) string {
		if b, ok := blobs[p]; ok || o.rev != "" {
			return b
		}
		// a work-tree file git does not track, or no git at all
		content, err := read(p)
		if err != nil {
			return ""
		}
		return hashObject(format, content)
	}
	sum, err := dump.Write(w, entries, calls, read, o.filter, tree)
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		fail("dump", "giraffe: "+out+": "+err.Error())
		return 1
	}
	// Only the path goes to stdout, so `f=$(giraffe dump)` is the file;
	// the summary goes to stderr, so it still reaches whoever ran it.
	fmt.Fprintln(stdout, out)
	fmt.Fprintf(stderr, "%d lines\t%.1fs\t%s\n", sum.Lines+1, time.Since(started).Seconds(), sum.NotParsedLine()) // the facts and the header
	return 0
}

// revFiles is every path of the tree of commit — blobs, links and
// submodules — with its size and, for the dump's file lines, what it is
// when giraffe keeps no entry for it.
func revFiles(ctx context.Context, root, commit string, assignments map[string]string) ([]dump.TreeFile, error) {
	b, err := gitBytes(ctx, root, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	var out []dump.TreeFile
	for _, rec := range strings.Split(string(b), "\x00") {
		meta, p, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 4 {
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		out = append(out, dump.TreeFile{Path: p, Size: size, Why: whyNotRead(f[0], p, assignments), Blob: f[2]})
	}
	return out, nil
}

// workFiles is every path git tracks in the work tree, as revFiles is
// for a commit; a tracked file missing from the work tree is left out.
func workFiles(ctx context.Context, root string, assignments map[string]string, format string) ([]dump.TreeFile, error) {
	b, err := gitBytes(ctx, root, "ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	var out []dump.TreeFile
	seen := map[string]bool{}
	for _, rec := range strings.Split(string(b), "\x00") {
		meta, p, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || seen[p] {
			continue
		}
		seen[p] = true
		var size int64
		full := filepath.Join(root, filepath.FromSlash(p))
		blob := f[1] // a submodule's commit as the index records it
		switch f[0] {
		case gitlinkMode:
			// the commit checked out there, which may differ; only where
			// the submodule has its own .git, else git answers for the
			// repository around it
			if _, err := os.Lstat(filepath.Join(full, ".git")); err == nil {
				if head, err := gitOutput(ctx, full, "rev-parse", "--verify", "HEAD"); err == nil && len(head) == len(blob) {
					blob = head
				}
			}
		case linkMode:
			target, err := os.Readlink(full)
			if err != nil {
				continue
			}
			size, blob = int64(len(target)), hashObject(format, []byte(target))
		default:
			content, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			size, blob = int64(len(content)), hashObject(format, content)
		}
		out = append(out, dump.TreeFile{Path: p, Size: size, Why: whyNotRead(f[0], p, assignments), Blob: blob})
	}
	return out, nil
}

const (
	gitlinkMode = "160000"
	linkMode    = "120000"
)

// whyNotRead is what a path is when giraffe keeps no entry for it: a
// submodule, a link, a name giraffe never reads, or else one a path
// rule excluded.
func whyNotRead(mode, p string, assignments map[string]string) string {
	switch {
	case mode == gitlinkMode:
		return dump.ReadSubmodule
	case mode == linkMode:
		return dump.ReadLink
	case exclude.Denied(p, assignments):
		return dump.ReadBinary
	}
	return dump.ReadExcluded
}

// objectFormat is the repository's object format, sha1 or sha256; sha1
// outside a repository.
func objectFormat(ctx context.Context, root string) string {
	if f, err := gitOutput(ctx, root, "rev-parse", "--show-object-format"); err == nil && f == "sha256" {
		return f
	}
	return "sha1"
}

// hashObject is the id git hash-object gives content, without its
// filters: the hash of "blob <size>\x00" and the bytes.
func hashObject(format string, content []byte) string {
	var h hash.Hash = sha1.New()
	if format == "sha256" {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

// gitOutput runs git under root and returns its output, trimmed.
func gitOutput(ctx context.Context, root string, args ...string) (string, error) {
	b, err := gitBytes(ctx, root, args...)
	return strings.TrimSpace(string(b)), err
}

// gitBytes runs git under root and returns its output.
func gitBytes(ctx context.Context, root string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return b, nil
}
