package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/query"
)

// TestParseOptions_Page (replacing  --offset;
// before the subcommand): --page parses as a positive
// integer, defaults to 1 when absent, and rejects a missing, zero,
// negative, or non-numeric value the same way --query rejects a
// missing one.
func TestParseOptions_Page(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantRest string
		wantPage int
		wantErr  bool
	}{
		{"absent defaults to one", []string{"find", "prefix"}, "find prefix", 1, false},
		{"present", []string{"--page", "3", "find", "prefix"}, "find prefix", 3, false},
		{"one is valid", []string{"--page", "1", "find", "prefix"}, "find prefix", 1, false},
		{"missing value", []string{"--page"}, "", 0, true},
		{"zero is invalid", []string{"--page", "0", "find", "prefix"}, "", 0, true},
		{"negative", []string{"--page", "-1", "find", "prefix"}, "", 0, true},
		{"non-numeric", []string{"--page", "three", "find", "prefix"}, "", 0, true},
		{"after find it is a word", []string{"find", "prefix", "--page", "3"}, "find prefix --page 3", 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, rest, err := parseOptions(tt.args)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error for args %v, got rest=%v page=%d", tt.args, rest, o.page)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for args %v: %v", tt.args, err)
			}
			if got := strings.Join(rest, " "); got != tt.wantRest || o.page != tt.wantPage {
				t.Fatalf("args %v: got rest=%q page=%d, want rest=%q page=%d", tt.args, got, o.page, tt.wantRest, tt.wantPage)
			}
		})
	}
}

// TestParseOptions_ValueIsVerbatim: an option that
// takes a value takes the next argument verbatim, whatever it starts
// with; nothing inside a value is interpreted.
func TestParseOptions_ValueIsVerbatim(t *testing.T) {
	o, rest, err := parseOptions([]string{"--query", "--x path:--y", "find", "usages"})
	if err != nil || o.query != "--x path:--y" || strings.Join(rest, " ") != "find usages" {
		t.Fatalf("got query=%q rest=%v err=%v", o.query, rest, err)
	}
	o, rest, err = parseOptions([]string{"--query", "kind:func", "--page", "2", "find", "usages"})
	if err != nil || o.query != "kind:func" || o.page != 2 || strings.Join(rest, " ") != "find usages" {
		t.Fatalf("got query=%q page=%d rest=%v err=%v", o.query, o.page, rest, err)
	}
	if _, _, err := parseOptions([]string{"--query"}); err == nil {
		t.Fatalf("--query without a value was accepted")
	}
	if _, _, err := parseOptions([]string{"--query", "a:b", "--query", "c:d", "find", "x"}); err == nil {
		t.Fatalf("--query twice was accepted")
	}
}

// TestParseOptions_EverythingAfterFindIsAWord: the
// options end at the subcommand; every argument after find is a word,
// exactly as given — find, prepare, --help, --query, --show-kind, -rn,
// a path, a pattern.
func TestParseOptions_EverythingAfterFindIsAWord(t *testing.T) {
	for _, tail := range [][]string{
		{"--help"},
		{"find", "usages"},
		{"prepare"},
		{"--query", "kind:func"},
		{"--show-kind", "ShowKind"},
		{"-rn", "tallies"},
		{"-i", "order\\|item.*ship", "--type", "Plain Crate"},
		{"header", "--offset", "8"},
		{"Send", "crate/parcels.go"},
		{"usages", "--"},
	} {
		args := append([]string{"find"}, tail...)
		o, rest, err := parseOptions(args)
		if err != nil || o.hasQuery || o.page != 1 || o.help || strings.Join(rest, "\x00") != strings.Join(args, "\x00") {
			t.Errorf("args %q: got rest=%q opts=%+v err=%v", args, rest, o, err)
		}
	}
}

// TestRun_Grammar: run in a directory with no
// repository. --help and no arguments print the usage, exit 0; find
// with nothing to search, prepare with arguments, and anything else
// where the subcommand belongs exit 2 — and none of them does any index
// work: no .giraffe appears.
func TestRun_Grammar(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	tests := []struct {
		args []string
		want int
	}{
		{nil, 0},
		{[]string{"--help"}, 0},
		{[]string{"--query", "kind:func", "--help"}, 0},
		{[]string{"find"}, 2},
		{[]string{"--page", "2", "find"}, 2},
		{[]string{"--query"}, 2},
		{[]string{"--page", "x", "find", "a"}, 2},
		{[]string{"--query", "kind:func"}, 2},
		{[]string{"station", "tallies"}, 2},
		{[]string{"--query", "kind:func", "station", "tallies"}, 2},
		{[]string{"--prepare"}, 2},
		{[]string{"-h"}, 2},
		{[]string{"help"}, 2},
		{[]string{"-rn", "tallies"}, 2},
		{[]string{"prepare", "extra"}, 2},
		{[]string{"--page", "2", "prepare"}, 2},
	}
	for _, tt := range tests {
		if got := run(t.Context(), tt.args); got != tt.want {
			t.Errorf("run(%q) = %d, want %d", tt.args, got, tt.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".giraffe")); err == nil {
		t.Fatalf("a .giraffe directory was created by a call that must do no index work")
	}
}

// TestCommandLine: the redirect line names the exact
// command to run instead, in the grammar — the options as given
// before find, the arguments as given after it, quoted for a shell
// where they need it.
func TestCommandLine(t *testing.T) {
	tests := []struct {
		o    options
		rest []string
		want string
	}{
		{options{page: 1}, []string{"station", "tallies"}, "giraffe find station tallies"},
		{options{page: 1}, []string{"-rn", "tallies"}, "giraffe find -rn tallies"},
		{options{page: 1}, []string{"parcels overflow"}, "giraffe find 'parcels overflow'"},
		{options{page: 1}, []string{"order\\|item.*ship"}, `giraffe find 'order\|item.*ship'`},
		{options{page: 1}, []string{"it's"}, `giraffe find 'it'\''s'`},
		{options{page: 2, query: "kind:func", hasQuery: true}, []string{"usages"}, "giraffe --query kind:func --page 2 find usages"},
		{options{page: 1, query: "--x path:--y", hasQuery: true}, []string{"usages"}, "giraffe --query '--x path:--y' find usages"},
	}
	for _, tt := range tests {
		if got := commandLine(tt.o, "find", tt.rest); got != tt.want {
			t.Errorf("commandLine(%+v, %q) = %q, want %q", tt.o, tt.rest, got, tt.want)
		}
	}
}

// TestHelpText_StaysSmall (from ): the help is read
// once by every caller and then re-read on every later turn of theirs;
// it is bounded the way a result page is, so that explaining the tool
// never costs more than one answer from it. It states the grammar
// : every option, before find; every argument after find
// a word; prepare; and what the range on a result line is for, and
// that callers: is where a name is called, and the map's line, so the
// limit is 1150.
func TestHelpText_StaysSmall(t *testing.T) {
	const limit = 1150
	if len(helpText) > limit {
		t.Fatalf("helpText is %d bytes, over the %d-byte limit", len(helpText), limit)
	}
	for _, must := range []string{"giraffe find <word>", "giraffe prepare", "giraffe --help", "--query 'attr:value ...' find", "--page N find", "browse a place", "line:A-B", "sed -n 'A,Bp'", "callers:", "Options go before find", "every argument after find is a word"} {
		if !strings.Contains(helpText, must) {
			t.Errorf("helpText does not mention %q", must)
		}
	}
}

// TestHelpText_NamesEveryCommand: the help names every command a person
// uses, and not lsp, which install does not offer.
func TestHelpText_NamesEveryCommand(t *testing.T) {
	for _, c := range []string{"giraffe find", "giraffe prepare", "giraffe map", "giraffe dump", "giraffe install", "| update", "| uninstall", "giraffe mcp"} {
		if !strings.Contains(helpText, c) {
			t.Errorf("helpText does not name %q", c)
		}
	}
	if strings.Contains(helpText, "lsp") {
		t.Error("helpText names lsp")
	}
}

// the directory a word of the call names — a segment
// containing the word — gets its own block; the most populous such
// directory when several; none when no word names one or the call
// already narrows by path:.
func TestWordDir(t *testing.T) {
	m := []entry.Entry{{Path: "pkg/reserve/a.go"}, {Path: "pkg/reserve/b.go"}, {Path: "pkg/reserve/c.go"}, {Path: "pkg/server/reserve.go"}, {Path: "pkg/exec/x.go"}, {Path: "pkg/exec/y.go"}, {Path: "pkg/exec/z.go"}, {Path: "pkg/exec/w.go"}, {Path: "main.go"}}
	if d, n := wordDir(m, []string{"reserve", "spare"}, nil); d != "pkg/reserve" || n != 3 {
		t.Errorf("got %q %d, want pkg/reserve 3", d, n)
	}
	if d, _ := wordDir(m, []string{"spare", "quit"}, nil); d != "" {
		t.Errorf("no word names a directory: got %q", d)
	}
	if d, _ := wordDir(m, []string{"reserve"}, query.Filter{"path": {"pkg"}}); d != "" {
		t.Errorf("a call already narrowed by path: got %q", d)
	}
}

// a word only text can hold is looked for in the files'
// text whatever it matched; a word that could be a name is not.
func TestNameLike(t *testing.T) {
	for w, want := range map[string]bool{"Ship": true, "parcels_full": true, "parcels-full": false, `"x"`: false, "a.b": false} {
		if got := nameLike(w); got != want {
			t.Errorf("nameLike(%q) = %v, want %v", w, got, want)
		}
	}
}

// TestTextSites_ReadsEveryIndexedTextFile: a word
// that is only in a document or a data file is found — a file with no
// language is read too — and a binary file is not.
func TestTextSites_ReadsEveryIndexedTextFile(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.go":      "package a\n",
		"notes.md":  "# Notes\n\nthe quokkaword lives here\n",
		"data.json": "{\"key\": \"jsononlyword\"}\n",
		"image.bin": "\x00\x01quokkaword\x00",
		"lib/x.ts":  "export const y = 1\n",
	}
	var es []entry.Entry
	for p, c := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		lang := ""
		switch filepath.Ext(p) {
		case ".go":
			lang = "go"
		case ".ts":
			lang = "typescript"
		}
		es = append(es, entry.FileEntry(p, "p", lang))
	}
	st := searchState{roots: []rootSource{{dir: dir, src: query.Slice(es)}}}
	sites, n, searched := st.textSites("quokkaword")
	if n != 1 || len(sites) != 1 || !strings.HasPrefix(sites[0], "notes.md:3:") {
		t.Errorf("quokkaword: sites %v in %d files, want notes.md:3 only", sites, n)
	}
	if searched != 4 {
		t.Errorf("searched %d files, want 4 (every text file, not the binary one)", searched)
	}
	if sites, n, _ := st.textSites("jsononlyword"); n != 1 || !strings.HasPrefix(sites[0], "data.json:1:") {
		t.Errorf("jsononlyword: sites %v in %d files, want data.json:1", sites, n)
	}
}

// TestSplitWords: an argument with spaces is
// several words; find 'a b c' asks what find a b c asks.
func TestSplitWords(t *testing.T) {
	got := splitWords([]string{"implements Ledger List Entry", "x", "  y\tz  ", ""})
	if want := "implements Ledger List Entry x y z"; strings.Join(got, " ") != want || len(got) != 7 {
		t.Fatalf("splitWords = %q, want the words of %q", got, want)
	}
}

// TestTextSites_AWholeNumber: the text fallback
// matches a word as names are matched — 50000 is not found inside
// 250000, and the site named is the line that holds 50000 itself.
func TestTextSites_AWholeNumber(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"client.go": "package a\n\n// too long: 250000 bytes\nvar x = 1\n",
		"walk.go":   "package a\n\n// was 250000\nconst maxWalk = 50000\n",
	}
	var es []entry.Entry
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		es = append(es, entry.FileEntry(p, "p", "go"))
	}
	st := searchState{roots: []rootSource{{dir: dir, src: query.Slice(es)}}}
	sites, n, _ := st.textSites("50000")
	if n != 1 || len(sites) != 1 || sites[0] != "walk.go:4: const maxWalk = 50000" {
		t.Fatalf("50000: sites %q in %d files, want walk.go:4 only", sites, n)
	}
}

// TestFind_AWordOnlyTheTextHolds: a word that no
// name, doc comment or path holds as a word goes to the files' text,
// alone or beside words that did match.
func TestFind_AWordOnlyTheTextHolds(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"client.go": "package a\n\n// tooLong matches \"too long: 250000 bytes\".\nvar tooLong = 1\n",
		"walk.go":   "package a\n\n// maxWalk bounds the walk.\nconst maxWalk = 50000\n",
	}
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	for _, args := range [][]string{{"find", "50000"}, {"find", "maxWalk", "tooLong", "50000"}} {
		out, err := os.CreateTemp(t.TempDir(), "out")
		if err != nil {
			t.Fatal(err)
		}
		saved := stdout
		stdout = &recorder{w: out}
		code := run(t.Context(), args)
		stdout = saved
		page, _ := os.ReadFile(out.Name())
		out.Close()
		if code != 0 || !strings.Contains(string(page), "walk.go:4: const maxWalk = 50000") {
			t.Errorf("giraffe %q (exit %d) does not name walk.go:4:\n%s", args, code, page)
		}
		if strings.Contains(string(page), "\n## results: 50000\nname:tooLong") {
			t.Errorf("giraffe %q matched 50000 inside 250000:\n%s", args, page)
		}
	}
}

// TestFind_Stdin: with --stdin, find searches the
// words of what stdin holds as well, quotes, backticks and dollar signs
// in it included, as it searches a sentence given as an argument.
func TestFind_Stdin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "walk.go"), []byte("package a\n\n// maxWalk bounds the walk.\nconst maxWalk = 50000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	savedOut, savedIn := stdout, stdin
	stdout = &recorder{w: out}
	stdin = strings.NewReader("---\ntitle: \"the walk's `bound`\"\n$HOME (50000) entries\n")
	code := run(t.Context(), []string{"--stdin", "find"})
	stdout, stdin = savedOut, savedIn
	page, _ := os.ReadFile(out.Name())
	out.Close()
	if code != 0 || !strings.Contains(string(page), "walk.go:4: const maxWalk = 50000") {
		t.Errorf("giraffe --stdin find (exit %d) does not name walk.go:4:\n%s", code, page)
	}
}

// TestFindWords: a sentence passed to find is
// searched as its words — edge punctuation off, function words dropped
// while others remain, each word once, identifier-like words first.
func TestFindWords(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"the bounded scan (50000) that matches a quoted title against the shelf's records in pkg/archive, and the duplicate entry handling",
			"50000 pkg/archive bounded scan matches quoted title shelf's records duplicate entry handling"},
		{"where is ListFiles defined?", "ListFiles defined"},
		{"the", "the"},
		{"in the", "in the"},
		{"-- ListFiles", "ListFiles --"},
		{"x_y walk HTTP a.b x_y", "x_y HTTP a.b walk"},
	} {
		if got := strings.Join(findWords([]string{c.in}), " "); got != c.want {
			t.Errorf("findWords(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestFind_UsesImplementersAndFiles: the
// three things a reader would otherwise grep for after a page — a constant's
// uses in its own package, what implements an interface, whether a
// file of that name is there at all — are on the page.
func TestFind_UsesImplementersAndFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"walk.go":   "package a\n\n// maxWalk bounds the walk.\nconst maxWalk = 50000\n\nfunc step(n int) bool {\n\treturn n >= maxWalk\n}\n",
		"lister.go": "package a\n\n// Lister lists.\ntype Lister interface {\n\tList() []string\n\tCount() int\n}\n",
		"impl.go":   "package a\n\ntype dirLister struct{}\n\nfunc (dirLister) List() []string { return nil }\nfunc (dirLister) Count() int    { return 0 }\n\ntype half struct{}\n\nfunc (half) List() []string { return nil }\n",
	}
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	saved := stdout
	stdout = &recorder{w: out}
	code := run(t.Context(), []string{"find", "maxWalk", "Lister", "closed.md", "walk.go"})
	stdout = saved
	b, _ := os.ReadFile(out.Name())
	out.Close()
	page := string(b)
	for _, want := range []string{
		"  uses:\n    walk.go:7 in step: return n >= maxWalk\n",
		"  implemented by: dirLister impl.go:3\n",
		"files: no path of the 3 files indexed ends in closed.md\n",
		"files: walk.go\n",
	} {
		if code != 0 || !strings.Contains(page, want) {
			t.Errorf("giraffe find (exit %d) does not print %q:\n%s", code, want, page)
		}
	}
	if strings.Contains(page, "half impl.go") {
		t.Errorf("a type with only some of the methods is listed as implementing:\n%s", page)
	}
}

// TestFind_DocsTextAndNamedPaths: a word some name
// holds is also looked for in the text of the files that declare
// nothing, and a word shaped like a directory's name says which
// directories and files carry that name, or that none does.
func TestFind_DocsTextAndNamedPaths(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"status.go":          "package a\n\n// StatusAmbiguous is a status.\nconst StatusAmbiguous = \"ambiguous\"\n",
		"guide/contract.md":  "# Contract\n\nThe status is one of: present | absent | ambiguous.\n",
		"guide/overview.txt": "nothing here\n",
	}
	for p, c := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	saved := stdout
	stdout = &recorder{w: out}
	code := run(t.Context(), []string{"find", "ambiguous", "guide", "manifest"})
	stdout = saved
	b, _ := os.ReadFile(out.Name())
	out.Close()
	page := string(b)
	for _, want := range []string{
		"text outside the code: in 1 of the 2 files that declare nothing:\n    guide/contract.md:3: The status is one of: present | absent | ambiguous.\n",
		"files: guide/ (2 files)\n",
		"files: no directory or file in the 3 files' paths is named manifest\n",
	} {
		if code != 0 || !strings.Contains(page, want) {
			t.Errorf("giraffe find (exit %d) does not print %q:\n%s", code, want, page)
		}
	}
}
