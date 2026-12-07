// Command giraffe is a search command, kept in the repository it indexes,
// that answers "does something like this already exist?" before new code
// is written. Its grammar is run's.
package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/sopranoworks/giraffe/internal/crash"
	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/gconfig"
	"github.com/sopranoworks/giraffe/internal/index"
	"github.com/sopranoworks/giraffe/internal/lang"
	"github.com/sopranoworks/giraffe/internal/limits"
	"github.com/sopranoworks/giraffe/internal/output"
	"github.com/sopranoworks/giraffe/internal/query"
	"github.com/sopranoworks/giraffe/internal/scanner"
	"github.com/sopranoworks/giraffe/internal/skillinst"
	"github.com/sopranoworks/giraffe/internal/usagelog"
	"github.com/sopranoworks/giraffe/skill"
)

func main() {
	args := os.Args[1:]
	if usagelog.Command(args) == "map" {
		mapMode = true
		quiet()
	}
	cfgDir := gconfig.Dir()
	if gconfig.Load(cfgDir).Log && cfgDir != "" {
		root, _ := os.Getwd()
		if r, err := filepath.EvalSymlinks(root); err == nil {
			root = r
		}
		ulog = usagelog.Begin(filepath.Join(cfgDir, "log"), version(), root, args)
	}
	crash.SetHandler(died)

	cfg, err := limits.FromEnv()
	if err != nil {
		fmt.Fprintln(stderr, "giraffe:", err)
		finish(failCode())
	}
	// The resource wrapper runs before anything else: a failure from
	// here on is the command dying, never the host.
	ctx, cancel, err := limits.Enforce(context.Background(), cfg)
	if err != nil {
		fmt.Fprintln(stderr, "giraffe:", err)
		finish(failCode())
	}

	done := make(chan struct{})
	if interactive(args) {
		// install and update wait for a person's answer: the timeout is
		// for a search, not for them.
		cancel()
		ctx, cancel = context.WithCancel(context.Background())
	} else {
		go limits.Watch(ctx, done, cfg, func(msg string) {
			ulog.Fail("timeout", strings.TrimSpace(msg))
			ulog.End(1, stdout.String(), stderr.String())
		})
	}

	code := guarded(ctx, args)
	close(done)
	cancel()
	finish(code)
}

// failCode is the exit code of a failure before the command ran: 2, or
// 0 for map, which never fails a session (map.go).
func failCode() int {
	if mapMode {
		return 0
	}
	return 2
}

// guarded runs the command, a panic in it going to died.
func guarded(ctx context.Context, args []string) int {
	defer crash.Handle()
	return run(ctx, args)
}

// finish writes the end record and ends the process.
func finish(code int) {
	ulog.End(code, stdout.String(), stderr.String())
	os.Exit(code)
}

// died is what a panic comes to: recorded, then the
// process ends as it did before the log — the panic message and the
// goroutine's stack on standard error, exit code 2.
func died(v any, stack []byte) {
	// Several goroutines can panic at once: the first one ends the
	// process, the others wait for that.
	dying.Lock()
	var text string
	switch x := v.(type) {
	case error:
		text = x.Error()
	case string:
		text = x
	case fmt.Stringer:
		text = x.String()
	default:
		text = fmt.Sprintf("(%T) %v", v, v)
	}
	ulog.Fail("panic", text+"\n\n"+string(stack))
	if mapMode {
		// map never fails a session: recorded, nothing printed, exit 0.
		ulog.End(0, stdout.String(), stderr.String())
		os.Exit(0)
	}
	ulog.End(2, stdout.String(), stderr.String())
	fmt.Fprintf(os.Stderr, "panic: %s\n\n%s", text, stack)
	os.Exit(2)
}

// dying is held, for good, by the first panic.
var dying sync.Mutex

// interactive is whether the command runs on a person's or a session's
// time rather than a search's: install and update ask questions, and lsp
// serves a session for as long as it lasts, as mcp does — its
// requests have a bound of their own (lspBound).
func interactive(args []string) bool {
	c := usagelog.Command(args)
	return c == "install" || c == "update" || c == "uninstall" || c == "lsp" || c == "mcp"
}

// baseVersion is the version of the source tree; a binary built by
// `go install …@v0.1.0` reports the module version it was built from.
const baseVersion = "v0.1.0"

func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(bi.Main.Version, "v") && !strings.Contains(bi.Main.Version, "+dirty") {
		return bi.Main.Version
	}
	return baseVersion
}

// ulog is this invocation's usage log; nil when the log is off.
var ulog *usagelog.Log

// stdout and stderr are the streams giraffe prints to, each keeping a
// copy of what went through it for the usage log. They print exactly
// what was written.
var (
	stdout = &recorder{w: os.Stdout}
	stderr = &recorder{w: os.Stderr}
)

// stdin is what --stdin reads find's words from: a
// skill passes the person's text through a quoted here-document, where
// no quote, backtick or dollar sign in it reaches the shell.
var stdin io.Reader = os.Stdin

// recorder passes writes through to w and keeps the first recorderCap
// bytes of them for the log; n counts all.
type recorder struct {
	w   *os.File
	mu  sync.Mutex
	buf []byte
	n   int
}

const recorderCap = 1 << 20

func (r *recorder) Write(p []byte) (int, error) {
	n, err := r.w.Write(p)
	r.mu.Lock()
	r.n += n
	if room := recorderCap - len(r.buf); room > 0 {
		if n < room {
			room = n
		}
		r.buf = append(r.buf, p[:room]...)
	}
	r.mu.Unlock()
	return n, err
}

func (r *recorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}

// fail prints one line to standard error and records its kind.
func fail(kind string, msg string) {
	ulog.Fail(kind, msg)
	fmt.Fprintln(stderr, msg)
}

// rootResult is one project root's contribution to a `find` call: its own
// scan, its own local cache, its own freshness — merged with every
// other root's only after each is independently refreshed (one
// cache per root, not a shared one;  — that cache is never
// committed either).
type rootResult struct {
	root      string
	store     *index.Store
	stats     index.Stats
	commit    string
	exclusion []scanner.Pattern
}

// searchState is the outcome of resolving every root, refreshing its
// index, and merging the results — the work every subcommand needs
// before doing anything specific to itself. Building it once here keeps
// that shared setup in one place rather than copies that would drift
// .
type searchState struct {
	entries        query.Entries  // every root's store, merged; nothing decoded until Search/Suggest/Browse/Summarize actually range over it
	stores         []*index.Store // closed once this invocation is done querying — see run
	commitLine     string
	dispatched     int
	warnings       []string
	ignoreWarnings []string
	exclusions     []string
	// roots pairs each root directory with its own store, so a path an
	// argument names is resolved where repo-relative paths are relative
	// to.
	roots []rootSource
}

type rootSource struct {
	dir string
	src query.Entries
}

// options are what giraffe itself is given, before the subcommand
// — --query's value, --page's number, --stdin, --help.
// One rule decides every argument: what comes before the subcommand is
// giraffe's; everything after find is the search.
type options struct {
	query    string
	hasQuery bool
	page     int
	stdin    bool
	help     bool
}

// parseOptions reads giraffe's own options off the front of args and
// returns the rest, whose first element is where the subcommand
// belongs. An option that takes a value takes the next argument
// verbatim, whatever it starts with: nothing inside a value is
// interpreted. Anything that is not one of the listed options ends the
// options — it is the subcommand, or a mistake run reports.
func parseOptions(args []string) (options, []string, error) {
	o := options{page: 1}
	i := 0
	for ; i < len(args); i++ {
		switch args[i] {
		case "--query":
			if i+1 >= len(args) {
				return o, nil, fmt.Errorf("--query takes a value: giraffe --query 'attr:value ...' find <word>...")
			}
			if o.hasQuery {
				return o, nil, fmt.Errorf("--query given twice; one value carries every attribute: giraffe --query 'attr:value attr:value' find <word>...")
			}
			o.query, o.hasQuery = args[i+1], true
			i++
		case "--page":
			if i+1 >= len(args) {
				return o, nil, fmt.Errorf("--page takes a number: giraffe --page N find <word>...")
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				return o, nil, fmt.Errorf("--page must be a positive integer, got %q", args[i+1])
			}
			o.page = n
			i++
		case "--stdin":
			o.stdin = true
		case "--help":
			o.help = true
		default:
			return o, args[i:], nil
		}
	}
	return o, nil, nil
}

// run is the grammar, whole:
//
//	giraffe [options] find <word>...
//	giraffe prepare
//	giraffe lsp
//	giraffe --help
//	giraffe
//
// Every argument after find is a search word exactly as given — find,
// prepare, --help, --query, --show-kind, -rn: nothing after find is an
// option, dropped or interpreted. prepare builds or refreshes the
// index. --help and no arguments print the usage, exit 0, and touch no
// index. Anything else where the subcommand belongs gets one line
// naming the exact command to run instead, exit 2, and nothing is
// searched or guessed —  bare search, its silent dropping of
// -prefixed arguments and its path operands are gone with it.
func run(ctx context.Context, args []string) int {
	opts, rest, err := parseOptions(args)
	if err != nil {
		fail("usage", "giraffe: "+err.Error())
		return 2
	}
	if opts.help || len(args) == 0 {
		fmt.Fprint(stdout, helpText)
		staleLine()
		return 0
	}
	if len(rest) == 0 {
		fail("usage", "giraffe: nothing after the options; run: "+commandLine(opts, "find", []string{"<word>..."}))
		return 2
	}
	switch rest[0] {
	case "find":
		given := rest[1:]
		if opts.stdin {
			b, err := io.ReadAll(stdin)
			if err != nil {
				fail("usage", "giraffe: --stdin: "+err.Error())
				return 2
			}
			given = append(given, string(b))
		}
		words := findWords(given)
		if len(words) == 0 && !opts.hasQuery {
			fail("usage", "usage: giraffe [--query 'attr:value ...'] [--page N] find <word>... | giraffe --query 'attr:value ...' [--page N] find; giraffe --help explains")
			return 2
		}
		st, code := buildSearchState(ctx)
		defer func() {
			for _, s := range st.stores {
				_ = s.Close()
			}
		}()
		if code != 0 {
			return code
		}
		return runFind(words, opts, st)
	case "prepare":
		if len(rest) > 1 || opts.hasQuery || opts.page != 1 || opts.stdin {
			fail("usage", "giraffe: prepare takes no options and no arguments; run: giraffe prepare")
			return 2
		}
		code := runPrepare(ctx)
		if code == 0 {
			staleLine()
		}
		return code
	case "lsp":
		if len(rest) > 1 || opts.hasQuery || opts.page != 1 || opts.stdin {
			fail("usage", "giraffe: lsp takes no options and no arguments; run: giraffe lsp")
			return 2
		}
		lspGuard()
		return runLSP(ctx)
	case "mcp":
		if len(rest) > 1 || opts.hasQuery || opts.page != 1 || opts.stdin {
			fail("usage", "giraffe: mcp takes no options and no arguments; run: giraffe mcp")
			return 2
		}
		lspGuard()
		return runMCP(ctx)
	case "map":
		if len(rest) > 1 || opts.hasQuery || opts.page != 1 || opts.stdin {
			ulog.Fail("usage", "giraffe: map takes no options and no arguments; run: giraffe map")
			return 0
		}
		return runMap(ctx)
	case "install", "update", "uninstall":
		if opts.hasQuery || opts.page != 1 || opts.stdin {
			fail("usage", "giraffe: "+rest[0]+" takes no --query or --page; run: giraffe "+rest[0])
			return 2
		}
		env := skillEnv()
		if rest[0] == "update" || rest[0] == "uninstall" {
			if len(rest) > 1 {
				fail("usage", "giraffe: "+rest[0]+" takes no options and no arguments; run: giraffe "+rest[0])
				return 2
			}
			if rest[0] == "uninstall" {
				return skillinst.Uninstall(env)
			}
			return skillinst.Update(env)
		}
		o, err := skillinst.ParseOptions(rest[1:])
		if err != nil {
			fail("usage", "giraffe: "+err.Error())
			return 2
		}
		return skillinst.Install(env, o)
	}
	fail("usage", "giraffe: no bare search; run: "+commandLine(opts, "find", rest))
	return 2
}

// skillEnv is what install and update work with: the skill embedded in
// this binary, the global configuration, and the terminal.
func skillEnv() *skillinst.Env {
	home, _ := os.UserHomeDir()
	command, lspCommand := "", ""
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		command = skillinst.HookCommand(exe)
		lspCommand = exe
	}
	return &skillinst.Env{
		Skill:        skill.Text,
		DPGo:         skill.DPGo,
		Command:      command,
		LSPCommand:   lspCommand,
		LSPLanguages: lang.LanguageIDs(),
		MCPCommand:   lspCommand,
		CfgDir:       gconfig.Dir(),
		Home:         home,
		RepoDir:      repoDir,
		In:           bufio.NewReader(os.Stdin),
		Out:          stdout,
		Err:          stderr,
	}
}

// repoDir is the root of the git repository the current directory is
// in, "" outside one.
func repoDir() string {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// staleLine tells a person, in one line, that an installed skill is not
// the one this giraffe carries. Only the commands a
// person types call it — a bare giraffe, --help and prepare — never
// find, whose output an agent reads and pays for.
func staleLine() {
	n := skillinst.NotCurrent(gconfig.Dir(), skill.Text)
	switch {
	case n == 1:
		fmt.Fprintln(stdout, "giraffe: 1 installed skill is stale or changed by hand; run: giraffe update")
	case n > 1:
		fmt.Fprintf(stdout, "giraffe: %d installed skills are stale or changed by hand; run: giraffe update\n", n)
	}
}

// commandLine renders a command in the grammar from the options as
// given, a subcommand, and the arguments after it — what the redirect
// line names, so it can be pasted as it stands.
func commandLine(o options, sub string, rest []string) string {
	parts := []string{"giraffe"}
	if o.hasQuery {
		parts = append(parts, "--query", output.ShellWord(o.query))
	}
	if o.page != 1 {
		parts = append(parts, "--page", strconv.Itoa(o.page))
	}
	parts = append(parts, sub)
	for _, a := range rest {
		parts = append(parts, output.ShellWord(a))
	}
	return strings.Join(parts, " ")
}

// buildSearchState resolves every configured root, refreshes each one's
// index, and merges them into the state every subcommand searches over.
func buildSearchState(ctx context.Context) (searchState, int) {
	cwd, err := os.Getwd()
	if err != nil {
		fail("index", "giraffe: "+err.Error())
		return searchState{}, 1
	}
	homeRoot, err := scanner.Root(cwd)
	if err != nil {
		fail("index", "giraffe: "+err.Error())
		return searchState{}, 1
	}

	rootPaths, err := resolveRoots(homeRoot)
	if err != nil {
		fail("index", "giraffe: "+err.Error())
		return searchState{}, 1
	}

	var results []rootResult
	// closeAll releases every store opened so far — called on any error
	// return below, since a root failing partway through must not leak
	// the stores already opened for earlier roots. On success, ownership
	// of every store passes to the returned searchState instead (see
	// run's own defer), and closeAll is never called.
	closeAll := func() {
		for _, r := range results {
			_ = r.store.Close()
		}
	}
	var ignoreWarnings []string
	for _, r := range rootPaths {
		exclude, err := index.LoadExclude(r)
		if err != nil {
			fail("index", "giraffe: "+err.Error())
			closeAll()
			return searchState{}, 1
		}
		assignments, err := index.LoadExtensions(r)
		if err != nil {
			fail("index", "giraffe: "+err.Error())
			closeAll()
			return searchState{}, 1
		}
		scope := scanner.Scope{Exclude: exclude, Markers: lang.RegisteredMarkers()}

		store, stats, err := index.Refresh(ctx, r, scope, assignments)
		if err != nil {
			fail("index", "giraffe: "+err.Error())
			closeAll()
			return searchState{}, 1
		}
		commit, err := commitHash(ctx, r)
		if err != nil {
			commit = "none"
		}
		results = append(results, rootResult{root: r, store: store, stats: stats, commit: commit, exclusion: scope.Exclude})

		// the cache directory must never be committed — unlike
		// roots/exclude, which are hand-written and the operator's own
		// choice whether to commit, so they are not checked here. This is
		// not enforced by giraffe editing .gitignore ( forbids a
		// tool silently doing that) — only reported if it is missing.
		cachePath := filepath.Join(index.Dir, "cache")
		if _, statErr := os.Stat(filepath.Join(r, cachePath)); statErr == nil && notIgnored(ctx, r, cachePath) {
			ignoreWarnings = append(ignoreWarnings,
				fmt.Sprintf("%s is not ignored by git in %s (add it to .gitignore yourself; giraffe will not)", cachePath, filepath.Base(r)))
		}
	}

	labels, labelNotices := rootLabels(results)
	ignoreWarnings = append(ignoreWarnings, labelNotices...)

	var totalDispatched int
	var warnings []string
	var commitParts []string
	exclusionSet := make(map[string]bool)
	sources := make([]query.Entries, len(results))
	stores := make([]*index.Store, len(results))
	roots := make([]rootSource, len(results))
	for i, r := range results {
		// The home root is results[0] (resolveRoots puts it first) and is
		// searched whole; every other root is presented as foreign, its
		// unexported declarations hidden (narrowed by
		// to other roots).
		sources[i] = r.store
		if i > 0 {
			sources[i] = query.Foreign(r.store, r.stats.RootProject, labels[i])
		}
		stores[i] = r.store
		roots[i] = rootSource{dir: r.root, src: r.store}
		totalDispatched += r.stats.Dispatched
		warnings = append(warnings, r.stats.Warnings...)
		commitParts = append(commitParts, fmt.Sprintf("%s@%s", filepath.Base(r.root), r.commit))
		for _, p := range r.exclusion {
			exclusionSet[p.String()] = true
		}
	}
	exclusions := make([]string, 0, len(exclusionSet))
	for p := range exclusionSet {
		exclusions = append(exclusions, p)
	}

	// A single root keeps  original "commit <hash>" form exactly;
	// the "name@hash + name@hash" form only appears once there is
	// something to distinguish.
	commitLine := results[0].commit
	if len(results) > 1 {
		commitLine = strings.Join(commitParts, " + ")
	}

	ulog.Indexed(totalDispatched)
	return searchState{
		entries:        query.Concat(sources...),
		stores:         stores,
		commitLine:     commitLine,
		dispatched:     totalDispatched,
		warnings:       warnings,
		ignoreWarnings: ignoreWarnings,
		exclusions:     exclusions,
		roots:          roots,
	}, 0
}

// runFind implements `giraffe [--query ...] [--page N] find [<word>...]`.
// Two modes, both in the specification: a word searches and ranks
// by relevance (query.Search); no word — only --query — browses a place,
// everything at it in path/name order (query.Browse). At least one of
// the two must be given, or there is nothing to search or browse.
// --page (replacing  --offset) pages further into
// either mode's own ranking; it does not change what ranks where, only
// where the response budget starts reading from, and it is the same unit
// ## truncated now displays a position in.
//
// Zero results carries direction either way: a filter
// value the index does not have anywhere is diagnosed first
// (query.DiagnoseFilter — the more specific fact when both a filter and
// a word are present, since it is about the corpus's own value set, not
// about this particular search), then a missed word's own near-name
// suggestions (query.Suggest, unchanged, word-only). Browsing a place
// always carries a filter (the caller below rejects word=="" with an
// empty filter too), so it now gets direction on a miss the same as a
// search does — before  it got none at all.
func runFind(words []string, opts options, st searchState) int {
	queryRaw, page := opts.query, opts.page
	var err error
	var filter query.Filter
	if queryRaw != "" {
		filter, err = query.Parse(queryRaw, query.ValidAttributes(st.entries))
		if err != nil {
			fail("query", "giraffe: "+err.Error())
			return 2
		}
	}

	summary := output.Summarize(st.entries.All(), st.commitLine, st.dispatched, st.warnings, st.ignoreWarnings, st.exclusions)
	// Every command the answer prints to be typed back — the next page,
	// a narrowing — is this call in the grammar.
	summary.Call = output.Call{Query: queryRaw, Words: words}

	if len(words) == 0 {
		// Browsing a place: no search word to rank against.
		matches := query.Browse(st.entries, filter)
		if len(matches) == 0 {
			summary.TryNext = query.DiagnoseFilter(st.entries, filter)
		}
		fmt.Fprint(stdout, output.FormatFrom(summary, matches, page))
		return 0
	}

	// Every word is its own search, answered in the one reply
	//: a caller who already knows the three words it
	// will try pays for one index block, not three. Several words are
	// first ranked together: the entries that carry two
	// or more of them, more and rarer ones first, with how many entries
	// each word matched on its own.
	answers := make([]output.WordAnswer, 0, len(words)+1)
	if len(words) > 1 {
		matches, counts := query.Ranked(st.entries, words, filter)
		answers = append(answers, output.WordAnswer{Word: strings.Join(words, " "), Words: words, Counts: counts, Matches: matches})
		// a word of the call that names a directory —
		// a package named for its subject — is where a reader narrows
		// to next. That
		// directory's block follows the several-words block, as
		// --query path: to it would print it, showing what the wider
		// block did not.
		if dir, n := wordDir(matches, words, filter); n >= wordDirMin {
			near := query.Filter{}
			for k, v := range filter {
				near[k] = v
			}
			near["path"] = []string{dir}
			inDir, _ := query.Ranked(st.entries, words, near)
			usedFrom := st.usedFrom(dir)
			answers = append(answers, output.WordAnswer{Word: "in " + dir, Words: words, Matches: inDir, UsedFrom: usedFrom, UsedFromDone: true})
		}
	}
	for _, word := range words {
		a := output.WordAnswer{Word: word, Words: []string{word}, Matches: query.Search(st.entries, word, filter)}
		if (len(a.Matches) == 0 || !nameLike(word)) && len(filter) == 0 {
			a.Text, a.TextFiles, a.TextSearched = st.textSites(word)
		}
		if len(a.Matches) > 0 && nameLike(word) && !namesItself(a.Matches, word) && len(filter) == 0 {
			a.Text, a.TextFiles, a.TextSearched = st.textSitesOutsideCode(word)
			a.TextOutsideCode = true
		}
		if pathLike(word) && len(filter) == 0 {
			a.Files, a.FilesSearched = st.filesEnding(word)
			a.FilesDone = true
		}
		if dirLike(word) && len(filter) == 0 {
			a.Files, a.FilesSearched = st.pathsNamed(word)
			a.FilesDone, a.FilesNamed = true, true
		}
		if len(a.Matches) == 0 {
			if len(filter) > 0 {
				a.TryNext = append(a.TryNext, query.DiagnoseFilter(st.entries, filter)...)
			}
			a.TryNext = append(a.TryNext, query.Suggest(st.entries, word)...)
		}
		answers = append(answers, a)
	}
	// Where each result's name is called
	// is attached to the entries a page will print, and no
	// other: a broad word ranks thousands, the page shows eight, and a
	// callers list is a store read each.
	for i := range answers {
		answers[i].Matches = query.CodeFirst(answers[i].Matches)
	}
	for _, a := range answers {
		withCallers(a.Matches, page, st.entries)
	}
	withMembers(answers, page, st.entries)
	st.withImplementers(answers, page)
	summary.Sources = st.exactSources(words, answers)
	if page == 1 {
		summary.File = st.topFile(answers)
		summary.TopOutline = st.topOutline(answers)
	}
	fmt.Fprint(stdout, output.FormatWords(summary, answers, page))
	return 0
}

// withCallers attaches where each result's name is called
// to the entries page can print — the first page*output.PageSize
// of them, since a page holds at most PageSize and starts where the
// one before it ended (output.fitShare) — and no other:
// a broad word ranks thousands, a page shows eight, and a callers list
// is a store read each (see query.Entries.Callers). Enriching every
// entry up to this page, not only this page's window, is what lets the
// pages before it be fitted again exactly as they printed. The same
// enrichment-for-display exactSources does with a declaration's text,
// one step earlier.
func withCallers(matches []entry.Entry, page int, src query.Entries) {
	for i := 0; i < len(matches) && i < page*output.PageSize; i++ {
		matches[i] = query.WithCalls(query.WithCallers(matches[i], src), src)
	}
}

// withMembers attaches a type's members to the entries
// page can print, in every answer, with one pass over the index; the
// same window withCallers enriches.
func withMembers(answers []output.WordAnswer, page int, src query.Entries) {
	var targets []*entry.Entry
	for _, a := range answers {
		for i := 0; i < len(a.Matches) && i < page*output.PageSize; i++ {
			targets = append(targets, &a.Matches[i])
		}
	}
	query.WithMembers(targets, src)
}

// withImplementers attaches to each Go interface the page can print the
// types that declare every one of its methods: an
// interface's methods are read from its own lines, and every method
// in the index is grouped by its receiver's type and directory. A
// type whose group holds all of them is listed, as its type's entry
// when the index has one. One pass over the index, and only when an
// interface is on the page.
func (st searchState) withImplementers(answers []output.WordAnswer, page int) {
	type iface struct {
		e       *entry.Entry
		methods []string
	}
	var ifaces []iface
	for _, a := range answers {
		for i := 0; i < len(a.Matches) && i < page*output.PageSize; i++ {
			e := &a.Matches[i]
			if e.Kind != "type" || e.Lang != "go" || !strings.Contains(e.LineText, "interface") {
				continue
			}
			if ms := st.interfaceMethods(*e); len(ms) > 0 {
				ifaces = append(ifaces, iface{e, ms})
			}
		}
	}
	if len(ifaces) == 0 {
		return
	}
	type owner struct{ dir, name string }
	methods := map[owner]map[string]bool{}
	types := map[owner]entry.Entry{}
	firstPath := map[owner]string{}
	for e := range st.entries.All() {
		switch {
		case e.Kind == "method" && len(e.Position) > 1 && e.Position[1].Name == "receiver":
			o := owner{path.Dir(e.Path), e.Position[1].Value}
			if methods[o] == nil {
				methods[o] = map[string]bool{}
				firstPath[o] = e.Path
			}
			methods[o][e.Name] = true
		case e.Kind == "type" && len(e.Position) < 2:
			types[owner{path.Dir(e.Path), e.Name}] = e
		}
	}
	for _, f := range ifaces {
		var found []entry.Entry
		for o, ms := range methods {
			all := true
			for _, m := range f.methods {
				if !ms[m] {
					all = false
					break
				}
			}
			if !all {
				continue
			}
			if t, ok := types[o]; ok {
				found = append(found, t)
			} else {
				found = append(found, entry.Entry{Name: o.name, Path: firstPath[o]})
			}
		}
		sort.Slice(found, func(i, j int) bool {
			if found[i].Test != found[j].Test {
				return !found[i].Test
			}
			if found[i].Path != found[j].Path {
				return found[i].Path < found[j].Path
			}
			return found[i].Name < found[j].Name
		})
		f.e.Implementers = found
	}
}

// interfaceMethods is the names of the methods a Go interface declares
// itself, read from its own lines; nil when they do not parse as one.
// An embedded interface's methods are not followed.
func (st searchState) interfaceMethods(e entry.Entry) []string {
	for _, r := range st.roots {
		content, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(e.Path)))
		if err != nil {
			continue
		}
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
	return nil
}

// topOutline is the declarations of the file the several-word block's
// top result lies in:
// the outline names each with its range. nil when the block has
// no declaration on top.
func (st searchState) topOutline(answers []output.WordAnswer) *output.Outline {
	if len(answers) == 0 || len(answers[0].Counts) == 0 || len(answers[0].Matches) == 0 {
		return nil
	}
	top := answers[0].Matches[0]
	if top.Kind == entry.KindFile {
		return nil
	}
	var decls []entry.Entry
	for _, e := range query.Browse(st.entries, query.Filter{"path": []string{top.Path}}) {
		if e.Path == top.Path && e.Kind != entry.KindFile && e.EndLine > e.Line {
			decls = append(decls, e)
		}
	}
	if len(decls) < 2 {
		return nil
	}
	sort.SliceStable(decls, func(i, j int) bool { return decls[i].Line < decls[j].Line })
	return &output.Outline{Path: top.Path, Decls: decls}
}

// topFileBudget is the largest file a page carries whole.
const topFileBudget = 4096

// topFile is the first file among the first answer's first page of
// results, read whole, when it is no larger than topFileBudget
// : the words matched that file, and a small file is
// shown rather than named.
func (st searchState) topFile(answers []output.WordAnswer) *output.FileText {
	if len(answers) == 0 {
		return nil
	}
	// The several-word block's first page, then the block of the
	// directory a word names, which the page prints next
	//: a file that holds the words may rank there when a word of
	// the call names its directory.
	blocks := []output.WordAnswer{answers[0]}
	if len(answers) > 1 && strings.HasPrefix(answers[1].Word, "in ") {
		blocks = append(blocks, answers[1])
	}
	var e entry.Entry
	for _, blk := range blocks {
		for i, m := range blk.Matches {
			if i == output.PageSize {
				break
			}
			if m.Kind == entry.KindFile && m.Size <= topFileBudget {
				e = m
				break
			}
		}
		if e.Kind == entry.KindFile {
			break
		}
	}
	if e.Kind != entry.KindFile || e.Size > topFileBudget {
		return nil
	}
	for _, r := range st.roots {
		content, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(e.Path)))
		if err != nil || len(content) > topFileBudget {
			continue
		}
		return &output.FileText{Path: e.Path, Lines: strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")}
	}
	return nil
}

// maxUsedFrom bounds how many calling directories a used-from line
// names; usedFromScan bounds how many of the directory's declarations
// are looked up for their callers.
const (
	maxUsedFrom  = 6
	usedFromScan = 400
)

// usedFrom is where the code outside dir calls its declarations
// : each calling directory and its number of call
// sites, most first, from the callers the index already holds —
// what a reader who found a package greps for next (who uses it?).
// Test files are not counted.
func (st searchState) usedFrom(dir string) []string {
	counts := make(map[string]int)
	n := 0
	for _, e := range query.Browse(st.entries, query.Filter{"path": []string{dir}}) {
		if e.Kind == entry.KindFile || e.Test {
			continue
		}
		if n == usedFromScan {
			break
		}
		n++
		for _, c := range query.WithCallers(e, st.entries).Callers {
			if c.Test || strings.HasPrefix(c.Path, dir+"/") {
				continue
			}
			counts[path.Dir(c.Path)]++
		}
	}
	dirs := make([]string, 0, len(counts))
	for d := range counts {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if counts[dirs[i]] != counts[dirs[j]] {
			return counts[dirs[i]] > counts[dirs[j]]
		}
		return dirs[i] < dirs[j]
	})
	out := make([]string, 0, maxUsedFrom+1)
	for i, d := range dirs {
		if i == maxUsedFrom {
			out = append(out, fmt.Sprintf("+%d more", len(dirs)-i))
			break
		}
		out = append(out, fmt.Sprintf("%s %d", d, counts[d]))
	}
	return out
}

// speaksTo reports whether e, a declaration named exactly word, carries
// another of the call's words in its name, doc or path:
// a name typed alone is typed to see its declaration, but among other
// words an exact match that none of them touches — Start, a plugin's
// method, for "pod name prefix start time" — is a word that happens to
// be a name, and its text would fill ## source with something unasked.
func speaksTo(e entry.Entry, word string, words []string) bool {
	if len(words) < 2 {
		return true
	}
	text := strings.ToLower(e.Name + " " + e.DocText + " " + e.Doc + " " + e.Path)
	for _, w := range words {
		if strings.EqualFold(w, word) {
			continue
		}
		if strings.Contains(text, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// textSpeaksTo is speaksTo over the declaration's own text
// : a struct whose fields carry the other words
// speaks to them though its
// name and doc do not.
func (st searchState) textSpeaksTo(e entry.Entry, word string, words []string) bool {
	lines, ok := st.declarationLines(e)
	if !ok {
		return false
	}
	text := strings.ToLower(strings.Join(lines, "\n"))
	for _, w := range words {
		if !strings.EqualFold(w, word) && strings.Contains(text, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// topSources is how many of the several-word block's first results ##
// source prints.
const topSources = 2

// maxSources caps how many exact matches ## source reads from disk: the
// section's byte budget bounds what prints, this bounds what is opened
// for it - a word that names a method on forty types should not cost
// forty file reads.
const maxSources = 3

// exactSources reads the text of the declarations whose name is exactly
// one of words ( ## source), rarer words'
// first and each word's in its own answer's rank order, up to
// maxSources: a caller handed a
// result's range reads the file anyway, and a name typed exactly is
// most often typed to see that declaration. A declaration whose file
// cannot be read is skipped - its result line still names the range.
func (st searchState) exactSources(words []string, answers []output.WordAnswer) []output.Source {
	var out []output.Source
	seen := make(map[string]bool)
	// The several-word block's top result, when it is a declaration
	//: the best match for all the words is the one a
	// reader opens first.
	// Its first two.
	if len(answers) > 0 && len(answers[0].Counts) > 0 {
		for i, e := range answers[0].Matches {
			if i == topSources {
				break
			}
			if e.Kind == entry.KindFile || e.EndLine <= e.Line {
				continue
			}
			// The second only beside the first, in its file
			//: the reader is in that file's region already.
			if i > 0 && e.Path != answers[0].Matches[0].Path {
				continue
			}
			if lines, ok := st.declarationLines(e); ok {
				seen[e.Path+"\x00"+strconv.Itoa(e.Line)] = true
				out = append(out, output.Source{Entry: query.WithCallers(e, st.entries), Lines: lines})
			}
		}
	}
	// Rarer words first: a word that is the name of one declaration
	// among a few says more about what was asked than one on thousands.
	own := make([]output.WordAnswer, 0, len(answers))
	for _, a := range answers {
		if len(a.Counts) == 0 { // not the several-word block
			own = append(own, a)
		}
	}
	sort.SliceStable(own, func(i, j int) bool { return len(own[i].Matches) < len(own[j].Matches) })
	// Each word's exact declarations, in its answer's order; then one of
	// each word per round: a word declared three times
	// must not take every slot from the next word's one declaration.
	exact := make([][]entry.Entry, len(own))
	for i, a := range own {
		for _, e := range a.Matches {
			if e.Kind != entry.KindFile && e.EndLine != 0 && strings.EqualFold(e.Name, a.Word) && (speaksTo(e, a.Word, words) || st.textSpeaksTo(e, a.Word, words)) {
				exact[i] = append(exact[i], e)
			}
		}
	}
	for round := 0; ; round++ {
		more := false
		for i := range own {
			if round >= len(exact[i]) {
				continue
			}
			more = true
			if len(out) == maxSources {
				return out
			}
			e := exact[i][round]
			k := e.Path + "\x00" + strconv.Itoa(e.Line)
			if seen[k] {
				continue
			}
			seen[k] = true
			if lines, ok := st.declarationLines(e); ok {
				out = append(out, output.Source{Entry: query.WithCallers(e, st.entries), Lines: lines})
			}
		}
		if !more || len(out) == maxSources {
			return out
		}
	}
}

// nameLike reports whether word could be a declaration's name: letters,
// digits and underscores only. A word with anything else in it — a
// hyphen, a quote, a dot — is text a name cannot hold (a string, a
// message, a key), so its answer also says where it is in the files'
// text, whatever names or doc comments it matched.
func nameLike(word string) bool {
	for _, r := range word {
		if !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

// pathLike reports whether word is shaped like a file name or a path —
// a dot or a slash among letters, closed.md, cmd/worker — the words a
// caller asks with when what it wants to know is whether that file is
// there.
func pathLike(word string) bool {
	return !nameLike(word) && strings.ContainsAny(word, "./") && strings.IndexFunc(word, unicode.IsLetter) >= 0
}

// namesItself reports whether word, as typed, is the whole name of one
// of matches — which names hold only as a part
// or in another case. A word that is a
// name is answered by its declarations; one that names only hold may
// be what a document says.
func namesItself(matches []entry.Entry, word string) bool {
	for _, e := range matches {
		if e.Name == word {
			return true
		}
	}
	return false
}

// dirLike reports whether word is shaped like a directory's or a
// file's own name — lower-case letters, digits, hyphens and
// underscores, a letter among them: manifest, maintenance, docs — the
// words a caller greps a file listing for when what it wants to know
// is whether a directory or file of that name is there.
func dirLike(word string) bool {
	letter := false
	for _, r := range word {
		switch {
		case unicode.IsLower(r):
			letter = true
		case unicode.IsDigit(r) || r == '-' || r == '_':
		default:
			return false
		}
	}
	return letter
}

// pathsNamed is, for a directory-shaped word, the indexed directories
// whose own name it is, each as dir/ with how many indexed files are
// under it, and the indexed files whose name before its first dot is
// it, case folded, in index order; and how many file paths were looked
// at.
func (st searchState) pathsNamed(word string) (paths []string, searched int) {
	dirFiles := map[string]int{}
	var dirs []string
	for _, r := range st.roots {
		for e := range r.src.All() {
			if e.Kind != entry.KindFile {
				continue
			}
			searched++
			parts := strings.Split(e.Path, "/")
			for i, part := range parts[:len(parts)-1] {
				if strings.EqualFold(part, word) {
					d := strings.Join(parts[:i+1], "/") + "/"
					if dirFiles[d] == 0 {
						dirs = append(dirs, d)
					}
					dirFiles[d]++
				}
			}
			base := parts[len(parts)-1]
			if i := strings.IndexByte(base, '.'); i > 0 {
				base = base[:i]
			}
			if strings.EqualFold(base, word) {
				paths = append(paths, e.Path)
			}
		}
	}
	named := make([]string, 0, len(dirs)+len(paths))
	for _, d := range dirs {
		named = append(named, fmt.Sprintf("%s (%d files)", d, dirFiles[d]))
	}
	return append(named, paths...), searched
}

// filesEnding is the indexed files whose path is word or ends with it
// after a slash — a directory's files when word ends in one — in index
// order, and how many file paths were looked at.
func (st searchState) filesEnding(word string) (files []string, searched int) {
	for _, r := range st.roots {
		for e := range r.src.All() {
			if e.Kind != entry.KindFile {
				continue
			}
			searched++
			p := e.Path
			if p == word || strings.HasSuffix(p, "/"+word) ||
				strings.HasSuffix(word, "/") && (strings.HasPrefix(p, word) || strings.Contains(p, "/"+word)) {
				files = append(files, p)
			}
		}
	}
	return files, searched
}

// maxTextSites bounds how many sites a word's text: lines name, one
// per file.
const maxTextSites = 8

// textSites reads every text file the index holds under its root, for
// word as a case-insensitive substring of its text: a
// word no name, doc comment or path contains may still be in a function
// body, a string, a document or a data file, and the answer says so, or
// says it is nowhere, instead of leaving that search to grep. It
// reads every indexed file, with or without a
// language: an answer of nowhere has looked everywhere the index holds.
// A file with a NUL byte in its first 8 KB is binary and not read. Code
// files come before test files. It returns the first site of each of
// the first maxTextSites files that hold it, how many files hold it,
// and how many were read.
func (st searchState) textSites(word string) (sites []string, files, searched int) {
	return st.textSitesIn(word, nil)
}

// textSitesOutsideCode is textSites over the files the index holds no
// declaration of — documents, data, configuration: a word names hold
// only as a part is answered by those names, and the contract or guide
// that states it is in no name or doc comment.
func (st searchState) textSitesOutsideCode(word string) (sites []string, files, searched int) {
	declares := map[string]bool{}
	for e := range st.entries.All() {
		if e.Kind != entry.KindFile {
			declares[e.Path] = true
		}
	}
	return st.textSitesIn(word, func(p string) bool { return !declares[p] })
}

// textSitesIn is textSites over the indexed files keep accepts, every
// one when keep is nil.
func (st searchState) textSitesIn(word string, keep func(path string) bool) (sites []string, files, searched int) {
	needle := strings.ToLower(word)
	var testSites []string
	for _, r := range st.roots {
		for e := range r.src.All() {
			if e.Kind != entry.KindFile || keep != nil && !keep(e.Path) {
				continue
			}
			content, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(e.Path)))
			if err != nil || isBinary(content) {
				continue
			}
			searched++
			// Where a part of the text begins, as names, doc comments and
			// paths are matched (query.IndexWord): 50000
			// is not found inside 250000 here either.
			i := query.IndexWord(string(content), needle)
			if i < 0 {
				continue
			}
			files++
			line := 1 + bytes.Count(content[:i], []byte("\n"))
			start := bytes.LastIndexByte(content[:i], '\n') + 1
			end := bytes.IndexByte(content[i:], '\n')
			if end < 0 {
				end = len(content) - i
			}
			text := strings.TrimSpace(string(content[start : i+end]))
			if len(text) > 160 {
				text = text[:160]
			}
			site := fmt.Sprintf("%s:%d: %s", e.Path, line, text)
			if e.Test {
				testSites = append(testSites, site)
			} else if len(sites) < maxTextSites {
				sites = append(sites, site)
			}
		}
	}
	for _, t := range testSites {
		if len(sites) == maxTextSites {
			break
		}
		sites = append(sites, t)
	}
	return sites, files, searched
}

// isBinary reports whether content looks binary: a NUL byte in its
// first 8 KB, the test git and grep use.
func isBinary(content []byte) bool {
	head := content
	if len(head) > 8192 {
		head = head[:8192]
	}
	return bytes.IndexByte(head, 0) >= 0
}

// declarationLines returns e's range from its file, under whichever
// root holds it.
func (st searchState) declarationLines(e entry.Entry) ([]string, bool) {
	for _, r := range st.roots {
		content, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(e.Path)))
		if err != nil {
			continue
		}
		lines := strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
		if e.Line < 1 || e.EndLine < e.Line || e.EndLine > len(lines) {
			return nil, false
		}
		return lines[e.Line-1 : e.EndLine], true
	}
	return nil, false
}

// helpText is what --help and a bare giraffe print (
// taking  text and adding the range;  grammar). It is
// the tool's whole self-description to a caller that has never seen it
// so it says what is indexed, what a result line carries and what to
// do with the range, how a browse lists a place, how --query matches,
// and, as plainly, what is not indexed. It is also read once and then
// re-read on every later turn of that caller's, so it is bounded like a
// result page:  first version was 1,975 bytes; this one says the same in under
// 1,000 (TestHelpText_StaysSmall). It is static and does no index work
// : what --query accepts here is what result lines
// print.  withdrew its last line, "Not
// indexed: call sites - grep for those": they are, and callers: says
// where. : test files are indexed too, and a callers:
// site now carries its own line, not just its place —
// so this says it is already there.
const helpText = `giraffe: an index of this repository's declarations (Go: types, funcs,
methods, fields, consts, vars) and files, tests included.

  giraffe find <word>...           entries whose name, doc or path
                                   has <word>, closest first;
                                   several: two or more first
  giraffe --query 'attr:value ...' find <word>...  the same, narrowed
  giraffe --query 'attr:value ...' find  browse a place, in file order
  giraffe --page N find <word>...  the next page
  giraffe --stdin find  words from stdin too
  giraffe prepare  build or refresh the index
  giraffe map  a map of this repository
  giraffe install | update  put this skill where agents read it
  giraffe --help  this text

Options go before find; every argument after find is a word.
line:A-B on a result is the declaration's extent: sed -n 'A,Bp' <path>
prints it. Under each: its source line, the doc line matched,
callers: its own sites; uses: a constant's or variable's; calls: what
its body calls. --query takes the attributes result lines print:
path:, callers:, calls: match a substring, the rest exactly. Bodies are
not indexed.
`

// runPrepare implements `giraffe prepare`
// . find already checks freshness and rebuilds
// what is stale before answering, so this has no bearing on
// correctness — buildSearchState does the whole job. It exists to move
// that cost out of the first search: on  a build is a fraction of
// a second inside a search's own timeout; on  it is seconds,
// and a person building it once, before an agent's first question,
// is what  always meant. Reuses output.Format with no matches
// rather than a second rendering path: the evidence
// that the refresh happened is the same ## index line find prints.
func runPrepare(ctx context.Context) int {
	st, code := buildSearchState(ctx)
	defer func() {
		for _, s := range st.stores {
			_ = s.Close()
		}
	}()
	if code != 0 {
		return code
	}
	summary := output.Summarize(st.entries.All(), st.commitLine, st.dispatched, st.warnings, st.ignoreWarnings, st.exclusions)
	fmt.Fprint(stdout, output.Format(summary, nil))
	return 0
}

// resolveRoots returns homeRoot plus every root listed in
// homeRoot/.giraffe/roots, each resolved to a
// canonical path and deduplicated.
func resolveRoots(homeRoot string) ([]string, error) {
	configured, err := index.LoadRoots(homeRoot)
	if err != nil {
		return nil, err
	}

	roots := []string{homeRoot}
	seen := map[string]bool{homeRoot: true}
	for _, p := range configured {
		resolved, err := resolveRootPath(homeRoot, p)
		if err != nil {
			return nil, fmt.Errorf(".giraffe/roots: %q: %w", p, err)
		}
		canon, err := scanner.Root(resolved)
		if err != nil {
			return nil, fmt.Errorf(".giraffe/roots: %q: %w", p, err)
		}
		if seen[canon] {
			continue
		}
		seen[canon] = true
		roots = append(roots, canon)
	}
	return roots, nil
}

func resolveRootPath(homeRoot, p string) (string, error) {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[2:])
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(homeRoot, p)
	}
	return p, nil
}

// rootLabels names each configured root for this invocation
// .  made two roots with the same project name an error
// , and no search ran at all: their projects would have merged under
// one project: value, so a filter on it would have spanned both without
// saying so. That still needs guarding, and is guarded without stopping:
// the home root (results[0]) keeps its own name; another root keeps its
// own too unless an earlier root already has it, and is then named by as
// many of its parent directories as make it unique (a/util, b/util),
// which ## warnings reports beside the other notices. query.Foreign shows a root's nested
// projects under its label, so they cannot meet the home root's either.
func rootLabels(results []rootResult) (labels []string, notices []string) {
	taken := make(map[string]string, len(results))
	for i, r := range results {
		label := r.stats.RootProject
		if i > 0 {
			parts := strings.Split(filepath.ToSlash(filepath.Clean(r.root)), "/")
			for n := 1; taken[label] != "" && n < len(parts); n++ {
				label = strings.Join(parts[len(parts)-1-n:len(parts)-1], "/") + "/" + r.stats.RootProject
			}
			if prev := taken[label]; prev != "" {
				label = r.root
			}
			if label != r.stats.RootProject {
				notices = append(notices, fmt.Sprintf("roots %s and %s share the project name %q: %s is shown as project:%s", taken[r.stats.RootProject], r.root, r.stats.RootProject, r.root, label))
			}
		}
		taken[label] = r.root
		labels = append(labels, label)
	}
	return labels, notices
}

func notIgnored(ctx context.Context, root, relPath string) bool {
	cmd := exec.CommandContext(ctx, "git", "check-ignore", "-q", relPath)
	cmd.Dir = root
	err := cmd.Run()
	if err == nil {
		return false // ignored
	}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return true // explicitly not ignored
	}
	return false // some other failure (e.g. git itself errored); do not report a false positive
}

func commitHash(ctx context.Context, root string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--short", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// wordDirMin is how many of the several-words results must lie in a
// directory a word names for its block to follow the several-words block.
const wordDirMin = 3

// wordDir is the directory a word of the call names, among the
// directories the several-words results lie in: one of
// its path segments contains the word, case aside, and it holds the most
// results of the directories that do. "" when no word names one, when
// the call already narrows by path:, or when the results are files at
// the root.
func wordDir(matches []entry.Entry, words []string, filter query.Filter) (string, int) {
	if _, narrowed := filter["path"]; narrowed {
		return "", 0
	}
	counts := make(map[string]int)
	for _, e := range matches {
		if d := path.Dir(e.Path); d != "." {
			counts[d]++
		}
	}
	best, n := "", 0
	for d, c := range counts {
		if c < wordDirMin || (c < n) || (c == n && d > best) {
			continue
		}
		if segmentNamed(d, words) {
			best, n = d, c
		}
	}
	return best, n
}

// segmentNamed reports whether a segment of dir contains one of words,
// case aside.
func segmentNamed(dir string, words []string) bool {
	for _, seg := range strings.Split(dir, "/") {
		lower := strings.ToLower(seg)
		for _, w := range words {
			if w != "" && strings.Contains(lower, strings.ToLower(w)) {
				return true
			}
		}
	}
	return false
}
