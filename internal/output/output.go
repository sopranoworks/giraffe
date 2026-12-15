// Package output renders one giraffe find answer: section-headed plain
// text, sections omitted when empty.
package output

import (
	"fmt"
	"iter"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/sopranoworks/giraffe/internal/entry"
)

const (
	// PageSize is how many results a page holds at most; a
	// --page is that many entries into the ranking, and the
	// window a caller enriches before printing (main attaches callers
	// to exactly the page's entries) is this wide.
	PageSize   = 8
	byteBudget = 2000
	narrowByN  = 3 // how many groups the truncated section suggests narrowing by

	// minShareResults and minShareBudget are the least one word of a
	// several-word answer gets.
	minShareResults = 3
	minShareBudget  = 1000

	// declCountThreshold gates declarations: on a file result:
	// a caller deciding whether to open the file or narrow
	// it first with --query wants to know when it holds unusually many,
	// and only then.
	//
	// size: has no threshold any more: the decision it exists for —
	// cat the file, or sed the range
	// a result line names — is one every file result faces. So every
	// file result carries it: " size:6837" is ten bytes or so, on file
	// entries only, against a 2,000-byte page.
	declCountThreshold = 40

	// maxCallers bounds how many call sites a result's callers: line
	// and a ## source header name: bounded because a
	// list of eighty is not read, not to save bytes — the remainder is
	// a count. Five: the sites query.orderCallers puts first are the
	// ones whose qualifier names the declaration's own type, and five
	// leaves room for a name with a few real callers to show all of
	// them while keeping the line to one line.
	maxCallers = 5
)

// Source is one declaration's text for ## source: the entry and the
// lines of its range.
type Source struct {
	Entry entry.Entry
	Lines []string
}

// FileText is a whole file a page carries under ## file:
// its repo-relative path and its lines.
type FileText struct {
	Path  string
	Lines []string
}

// Outline is a file's declarations, for ## outline.
type Outline struct {
	Path  string
	Decls []entry.Entry
}

// maxOutline caps how many declarations ## outline names.
const maxOutline = 40

// outlineSection renders ## outline: the file's declarations, name and
// range each, in source order, then a count of the rest.
func outlineSection(o *Outline) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## outline: %s\n", o.Path)
	parts := make([]string, 0, len(o.Decls))
	for i, d := range o.Decls {
		if i == maxOutline {
			parts = append(parts, fmt.Sprintf("+%d more", len(o.Decls)-i))
			break
		}
		parts = append(parts, d.Name+" "+d.LineRange())
	}
	b.WriteString(strings.Join(parts, " | "))
	b.WriteByte('\n')
	return b.String()
}

// sourceBudget bounds ## source the way byteBudget bounds a page:
// 6000, so a declaration typed exactly — a hundred-line method —
// prints whole rather than cut at its head, where the reader then
// opened the file for the rest.
const sourceBudget = 6000

// sourceSection renders ## source: each source's name, path and range,
// paste-ready like a result line, then its lines verbatim, until
// sourceBudget is spent. A source longer than the room left prints its
// first lines into half of that room, then the lines of the rest that
// carry the other search words — the most words first, each with its
// line number the way grep -n prints one — into the other half, and
// ends with the count of lines left and the sed that prints them from
// where the head stopped; nothing after it prints. The words are the call's own, matched as text, the way
// everything else on the page is.
func sourceSection(sources []Source, words []string) string {
	var b strings.Builder
	for _, src := range sources {
		e := src.Entry
		fmt.Fprintf(&b, "name:%s path:%s line:%s\n", quote(e.Name), quote(e.Path), e.LineRange())
		if c := callersLine(e.Callers, e.CallersElsewhere); c != "" { // where the name is called is part of the answer to a name typed exactly
			b.WriteString(c)
		}
		b.WriteString(callsLine(e))
		room := sourceBudget - b.Len()
		if textLen(src.Lines) <= room {
			for _, l := range src.Lines {
				b.WriteString(l)
				b.WriteByte('\n')
			}
			continue
		}
		headEnd := b.Len() + room/2
		i := 0
		for ; i < len(src.Lines) && b.Len()+len(src.Lines[i])+1 <= headEnd; i++ {
			b.WriteString(src.Lines[i])
			b.WriteByte('\n')
		}
		for _, wl := range wordLines(src.Lines[i:], e.Line+i, otherWords(words, e.Name)) {
			line := fmt.Sprintf("%d: %s\n", wl.number, wl.text)
			if b.Len()+len(line) > sourceBudget {
				break
			}
			b.WriteString(line)
		}
		fmt.Fprintf(&b, "... %d more lines: sed -n '%d,%dp' %s\n", len(src.Lines)-i, e.Line+i, e.EndLine, quote(e.Path))
		return b.String()
	}
	return b.String()
}

// textLen is the bytes lines take printed one a line.
func textLen(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	return n
}

// otherWords is words without the one that is name itself, lowered:
// the name is on every source's header already, and a recursive call
// aside is on no line of its body.
func otherWords(words []string, name string) []string {
	var out []string
	for _, w := range words {
		if !strings.EqualFold(w, name) {
			out = append(out, strings.ToLower(w))
		}
	}
	return out
}

// wordLine is one line of a source's remainder that carries at least
// one of the search words, numbered as in the file.
type wordLine struct {
	number int
	text   string
	words  int // how many distinct words it carries
}

// wordLines picks, from lines (the first of them numbered first), every
// line carrying one of lowerWords, the ones carrying the most distinct
// words first and, among equals, in file order. Whitespace around a
// line is trimmed: it is shown out of its indentation anyway.
func wordLines(lines []string, first int, lowerWords []string) []wordLine {
	var out []wordLine
	for i, l := range lines {
		ll := strings.ToLower(l)
		n := 0
		for _, w := range lowerWords {
			if strings.Contains(ll, w) {
				n++
			}
		}
		if n > 0 {
			out = append(out, wordLine{number: first + i, text: strings.TrimSpace(l), words: n})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].words != out[j].words {
			return out[i].words > out[j].words
		}
		return out[i].number < out[j].number
	})
	return out
}

// Summary is carried on the always-present ## index line, which shows
// the command actually ran, so it is whole-index totals, not counts
// scoped to one query. Dispatched is the
// one field that is specific to this invocation (how much work this run
// actually did) — named for exactly what it counts:
// files sent through lang.Extract this run, not files actually read.
// The two are different numbers (a file the
// generic module handles is dispatched without ever being opened), and
// "Reparsed" claimed the second when it always meant the first.
type Summary struct {
	Commit   string
	Symbols  int
	Packages int
	// UndocumentedExported and UndocumentedPackage report the
	// count of undocumented declarations separately by scope: one
	// mixed count reads as a regression the moment unexported
	// declarations — documented far less consistently — join the index,
	// when the exported figure has not
	// moved at all.
	UndocumentedExported int
	UndocumentedPackage  int
	Dispatched           int
	ShowProject          bool // true when the index spans more than one project
	// ShowLang mirrors ShowProject: lang costs a
	// line's worth of bytes per result the same way project does, so it
	// is only printed when more than one *known* value is actually
	// present — a single-language repository already knows what it is
	// written in (and ## index already says so via Languages below).
	// Unknown (Lang == "") is not a value for this count: a repository
	// that is all Go, plus assorted files nothing extracts from, still
	// has exactly one known language.
	ShowLang bool
	// ExtVaries reports, per known lang, whether more than one distinct
	// extension was observed for it ("print ext only when it
	// is not recoverable from lang"). Go registers one extension, so
	// ExtVaries["go"] is false and a result line never prints ext:go;
	// an operator who assigns both .h and .inc to "c" makes
	// ExtVaries["c"] true, and ext becomes real information again. This
	// is independent of ShowLang — a single-language C++ repository
	// still benefits from ext distinguishing .h from .cpp even though
	// lang itself never needs printing.
	ExtVaries map[string]bool
	// Call is the find call this answer is for, as typed:
	// every command the answer prints to be typed back is
	// composed from it, in the one grammar.
	Call Call
	// Sources are the declarations whose name is exactly one of the
	// search words, with their text:
	// printed under ## source after the answers, within
	// sourceBudget.
	Sources []Source
	// File is the answer's top result when that result is a small file,
	// whole: a file is the one result whose text the
	// page otherwise only names. Page 1 only; nil otherwise.
	File *FileText
	// TopOutline is the declarations of the file the several-word
	// block's top result lies in, every one with its range, in source
	// order: where a reader goes next in that file.
	// Page 1 only; nil when there is none.
	TopOutline *Outline
	// Languages and ByExt are the two ## index breakdowns:
	// what turns "0 symbols" into "unknown N" for a repository
	// giraffe cannot extract from at all, plus the raw
	// extension counts underneath it — a fact requiring no judgement,
	// unlike the guess an extension-to-language table would encode.
	// Pre-rendered here, not left as raw counts, so Format stays a pure
	// renderer.
	Languages string
	ByExt     string
	// Layout is the repository's top-level directories, most entries
	// first, each with the doc line of its shallowest code file that has
	// one: what the repository is made of, printed under
	// ## layout on a page where a word was found nowhere.
	Layout     []string
	Warnings   []string // parse failures; rendered "unparsed: ..."
	Notices    []string // other non-fatal cautions (e.g. an unignored local cache); rendered as-is
	Exclusions []string
	// TryNext is a short, evidence-backed direction offered only when a
	// find call returned zero results (an empty vocabulary search has to say
	// what to try instead). Never fabricated: populated only from
	// something actually observed in the index (query.Suggest).
	TryNext []string
}

// Summarize computes a Summary from the full current entry set and the
// stats of the Refresh that produced it. The ## index breakdown names
// only the languages that have entries in this index:
// a language with no entries is absent from the line, not "0".
func Summarize(entries iter.Seq[entry.Entry], commit string, dispatched int, warnings, notices, exclusions []string) Summary {
	projects := make(map[string]bool)
	positions := make(map[string]bool)
	languages := make(map[string]bool) // known langs only — see ShowLang
	extsByLang := make(map[string]map[string]bool)
	var undocExported, undocPackage, symbols int
	langCounts := make(map[string]int)
	extCounts := make(map[string]int)
	dirCounts := make(map[string]int)
	dirDoc := make(map[string]string)
	dirDocDepth := make(map[string]int)
	// One pass over the whole entry set computes every whole-index total
	// on the ## index line (entries stream lazily
	// from the store here — this still visits every entry, since these
	// are whole-index totals regardless of any query, but nothing beyond
	// the entry currently being summed is ever resident at once, unlike
	// the materialized slice this used to range over three times — once
	// here, once in languageBreakdown, once in extBreakdown).
	for e := range entries {
		symbols++
		projects[e.Project] = true
		langLabel := e.Lang
		if langLabel == "" {
			langLabel = unknownLang
		}
		langCounts[langLabel]++
		extLabel := e.Ext
		if extLabel == "" {
			extLabel = noExt
		}
		extCounts[extLabel]++
		if i := strings.IndexByte(e.Path, '/'); i > 0 {
			top := e.Path[:i]
			dirCounts[top]++
			if e.Kind == entry.KindFile && !e.Test && e.Doc != "" {
				depth := strings.Count(e.Path, "/")
				if d, ok := dirDocDepth[top]; !ok || depth < d || depth == d && e.Path < dirDoc[top+"\x00path"] {
					dirDoc[top], dirDocDepth[top], dirDoc[top+"\x00path"] = e.Doc, depth, e.Path
				}
			}
		}
		if e.Lang != "" {
			languages[e.Lang] = true
			if extsByLang[e.Lang] == nil {
				extsByLang[e.Lang] = make(map[string]bool)
			}
			extsByLang[e.Lang][e.Ext] = true
		}
		// A file entry is not a declaration;
		// counting its always-empty Doc would inflate "undocumented
		// exported" with something that was never meant to carry
		// documentation.
		if e.Doc == "" && e.Kind != entry.KindFile {
			if e.Exported {
				undocExported++
			} else {
				undocPackage++
			}
		}
		// Packages counts distinct language positions, not distinct
		// Position pairs: a method or field carries a second
		// pair — its receiver or containing type — after the file's
		// shared module/crate/namespace position, which is always
		// first. Counting every pair here would let "Packages" grow
		// with the number of distinct types, not packages.
		if len(e.Position) > 0 {
			p := e.Position[0]
			positions[p.Name+"="+p.Value] = true
		}
	}
	extVaries := make(map[string]bool, len(extsByLang))
	for l, exts := range extsByLang {
		extVaries[l] = len(exts) > 1
	}
	var languagesLine, byExtLine string
	if symbols > 0 {
		languagesLine = breakdownLine(langCounts)
		byExtLine = breakdownLine(extCounts)
	}
	return Summary{
		Commit:               commit,
		Symbols:              symbols,
		Packages:             len(positions),
		UndocumentedExported: undocExported,
		UndocumentedPackage:  undocPackage,
		Dispatched:           dispatched,
		ShowProject:          len(projects) > 1,
		ShowLang:             len(languages) > 1,
		ExtVaries:            extVaries,
		Languages:            languagesLine,
		ByExt:                byExtLine,
		Layout:               layoutLines(dirCounts, dirDoc),
		Warnings:             warnings,
		Notices:              notices,
		Exclusions:           exclusions,
	}
}

// maxLayout caps how many directories ## layout names.
const maxLayout = 16

// layoutLines renders ## layout: each top-level directory with its
// entry count and, when it has one, its doc line, most entries first.
func layoutLines(counts map[string]int, docs map[string]string) []string {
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
	if len(dirs) > maxLayout {
		dirs = dirs[:maxLayout]
	}
	lines := make([]string, len(dirs))
	for i, d := range dirs {
		lines[i] = fmt.Sprintf("%s/ %d", d, counts[d])
		if doc := docs[d]; doc != "" {
			lines[i] += " — " + doc
		}
	}
	return lines
}

// maxBreakdownShown caps how many buckets ## index names outright in
// either breakdown line, to keep the line readable: the same response-budget instinct
// already applies to a result line, extended here to a summary line
// for a repository with many languages or many extensions at once.
const maxBreakdownShown = 6

// unknownLang labels, in the ## index breakdown only, the bucket of
// entries with no known language (Lang == ""). Display text, never an
// attribute value: querying lang:unknown matches nothing, since no
// entry's Lang is ever literally "unknown" (absence is
// encoded by "", not a placeholder string).
const unknownLang = "unknown"

// noExt labels, in the ## index by-ext breakdown only, the bucket of
// files with no extension at all (Ext == "") — the known-extensionless
// files internal/lang/exclude now recognises
// (Makefile, LICENSE, ...). Display text, not an attribute value, the
// same way unknownLang is not.
const noExt = "(none)"

// unknownLang and noExt labels are applied, and the "go 412 | unknown
// 181" style breakdown lines built, inline in Summarize's single
// pass over entries now (avoiding two further full scans of
// the same iterator) rather than in their own functions ranging over a
// materialized slice a second and third time — see Summarize.

// breakdownLine renders a counts map as "key N | key N | ... | +M more"
// (pipe-separated),
// sorted by count descending then key, capped at maxBreakdownShown.
// Shared by languageBreakdown and extBreakdown: both
// are "sort a distribution, cap it, join it" with nothing
// language-specific in the rendering itself.
func breakdownLine(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	shown, more := keys, 0
	if len(shown) > maxBreakdownShown {
		more = len(shown) - maxBreakdownShown
		shown = shown[:maxBreakdownShown]
	}
	parts := make([]string, len(shown))
	for i, k := range shown {
		parts[i] = fmt.Sprintf("%s %d", k, counts[k])
	}
	line := strings.Join(parts, " | ")
	if more > 0 {
		line += fmt.Sprintf(" | +%d more", more)
	}
	return line
}

// Format renders the full answer for one find call, page 1 — the top of
// the ranking. Equivalent to FormatFrom with page 1.
func Format(s Summary, matches []entry.Entry) string {
	return FormatFrom(s, matches, 1)
}

// FormatFrom renders the full answer for one find call, at page (--page,
// 1-indexed, page 1 is the top of the ranking). A page
// beyond the last is not an error — it renders like a query with nothing
// left to show, the same as `page` being out of range for any other
// paginated listing.
//
// An earlier --offset was a count of entries to
// skip — a unit that matched nothing giraffe ever displays, so a caller
// who had just been shown "N more" had to invent the arithmetic to turn
// that into a number to type. --page replaces it outright.
// `--page` is the unit `## truncated` now displays (see truncatedLine),
// so the number a caller reads is the number they type — no multiply,
// no second flag to learn. page and pageSize convert to fit's own
// count-based offset right here, once, rather than teaching fit a second
// unit — fit already had exactly the right primitive (skip N entries),
// it was only ever reachable through the wrong-unit flag.
func FormatFrom(s Summary, matches []entry.Entry, page int) string {
	return FormatWords(s, []WordAnswer{{Matches: matches, TryNext: s.TryNext}}, page)
}

// WordAnswer is one search word's share of an answer:
// its ranked matches and, when there are none, its direction. Word is
// "" for the one unnamed answer of a browse or a single-answer caller.
type WordAnswer struct {
	Word    string
	Matches []entry.Entry
	TryNext []string
	// Words are the search words the answer is for, and Counts, when
	// several words were ranked together, how many
	// entries each matched on its own. A result prints the doc line
	// that carries most of Words.
	Words  []string
	Counts []int
	// Text is, for a word no name, doc comment or path contains, where
	// it occurs in the text of the index's files: the
	// search the none: answer used to leave to grep. TextFiles counts
	// the files, TextSearched how many were read; Text holds the first
	// sites, file:line: the line.
	Text []string
	// UsedFrom is, for the block of a directory a word names, where the
	// code outside that directory calls into it: each
	// calling directory with its count of call sites, most first. Nil
	// when not computed; empty when nothing outside calls in.
	UsedFrom     []string
	UsedFromDone bool
	TextFiles    int
	TextSearched int
	// Files is, for a word shaped like a file name or a path, the
	// indexed files whose path ends with it: whether
	// such a file is in the repository at all, which a search of names
	// and doc comments does not say. FilesDone marks it looked for, over
	// FilesSearched paths.
	Files         []string
	FilesDone     bool
	FilesSearched int
	// FilesNamed marks Files as, for a word shaped like a directory's
	// or a file's own name, the directories and files of that name
	// not the paths ending with it.
	FilesNamed bool
	// TextOutsideCode marks Text as, for a word some name holds, its
	// sites in the files that declare nothing — documents, data
	// — and TextSearched as how many of those were read.
	TextOutsideCode bool
}

// FormatWords renders one find call's answer for every word it was
// given, at page: the ## index block once, then each
// word's results, truncation and direction under headers naming the
// word when there is more than one, then ## warnings once. Before
// this, a caller with three words ran giraffe three times and read the
// index block and the warnings three times. A declaration an earlier
// word already showed on this page is not printed again. A named word
// that matched nothing says so, and what it was matched against,
// rather than leaving an answer with no results section to be read as
// one.
func FormatWords(s Summary, answers []WordAnswer, page int) string {
	if page < 1 {
		page = 1
	}

	var b strings.Builder

	indexLine := fmt.Sprintf("commit %s | symbols %d | packages %d | undocumented %d exported, %d package | dispatched %d",
		s.Commit, s.Symbols, s.Packages, s.UndocumentedExported, s.UndocumentedPackage, s.Dispatched)
	b.WriteString("## index\n")
	b.WriteString(indexLine)
	b.WriteByte('\n')
	if s.Languages != "" {
		fmt.Fprintf(&b, "languages: %s\n", s.Languages)
	}
	if s.ByExt != "" {
		fmt.Fprintf(&b, "by ext:    %s\n", s.ByExt)
	}
	// ## layout follows the index block, ahead of the answers:
	// a reader who cuts the page short (head -100) still
	// has what the repository is made of when a word was found nowhere.
	if len(s.Layout) > 0 && page == 1 && anyNowhere(answers) {
		b.WriteString("\n## layout\n")
		for _, l := range s.Layout {
			fmt.Fprintf(&b, "%s\n", l)
		}
	}

	// The byte budget is a safety limit, and a safety limit
	// with exceptions is not one. Everything printed ahead of ## results
	// counts against it — b.Len() at this point is exactly that: the
	// "## index" header, the index line, and (when present) the
	// languages: and by-ext: lines, none of which fit's own preambleLen
	// used to see. With several words each word's block gets the same
	// budget, the shared preamble counted against every one of them.
	preamble := b.Len()
	shownBefore := make(map[string]bool)
	printed := make(map[string]bool) // commands already on this page
	type span struct {
		start, end int
		word       string
		droppable  bool
	}
	var spans []span
	for _, a := range answers {
		blockStart := b.Len()
		named := len(answers) > 1
		header := func(section string) string {
			if named {
				return fmt.Sprintf("\n## %s: %s\n", section, quote(a.Word))
			}
			return fmt.Sprintf("\n## %s\n", section)
		}
		var fresh []entry.Entry
		for _, e := range a.Matches {
			if !shownBefore[entryKey(e)] {
				fresh = append(fresh, e)
			}
		}
		resultsHeader := header("results")
		preambleLen := preamble
		if len(fresh) > 0 {
			preambleLen += len(resultsHeader)
		}
		// The entries several words carry together get a page of their
		// own; each word's own answer shares the rest.
		share := len(answers)
		if len(a.Counts) > 0 {
			share = 1
		} else if len(answers) > 1 && len(answers[0].Counts) > 0 {
			share = len(answers) - 1
		}
		shown, short, remainder := fitForms(fresh, a.Words, s.ShowProject, s.ShowLang, s.ExtVaries, preambleLen, page, share)

		switch {
		case len(shown) > 0:
			b.WriteString(resultsHeader)
			if n := narrowerLine(a, s.Symbols); n != "" {
				b.WriteString(n)
			}
			if len(a.Counts) > 0 {
				b.WriteString(countsLine(a.Words, a.Counts))
			}
			for i, e := range shown {
				shownBefore[entryKey(e)] = true
				b.WriteString(resultLineIn(e, a.Words, s.ShowProject, s.ShowLang, s.ExtVaries, short[i]))
			}
			if a.TextSearched > 0 {
				b.WriteString(textLines(a))
			}
			if a.UsedFromDone {
				if len(a.UsedFrom) == 0 {
					fmt.Fprintf(&b, "used from outside %s: nowhere — every call into it is from inside it\n", strings.TrimPrefix(a.Word, "in "))
				} else {
					fmt.Fprintf(&b, "used from outside %s: %s\n", strings.TrimPrefix(a.Word, "in "), strings.Join(a.UsedFrom, " | "))
				}
			}
		case a.Word != "" && len(a.Matches) == 0 && len(a.Counts) > 0:
			b.WriteString(resultsHeader)
			b.WriteString(countsLine(a.Words, a.Counts))
			fmt.Fprintf(&b, "none: no name, doc comment or path among the index's %d entries contains two of these words (text inside bodies is not indexed)\n", s.Symbols)
		case a.Word != "" && len(a.Matches) == 0 && a.TextSearched > 0:
			b.WriteString(resultsHeader)
			fmt.Fprintf(&b, "none: no name, doc comment or path among the index's %d entries contains %s\n", s.Symbols, quote(a.Word))
			b.WriteString(textLines(a))
		case a.Word != "" && len(a.Matches) == 0:
			b.WriteString(resultsHeader)
			fmt.Fprintf(&b, "none: no name, doc comment or path among the index's %d entries contains %s (text inside bodies is not indexed)\n", s.Symbols, quote(a.Word))
		case a.Word != "" && len(fresh) == 0:
			b.WriteString(resultsHeader)
			b.WriteString("every match is shown above\n")
		}

		if a.FilesDone {
			b.WriteString(filesLine(a))
		}

		if len(remainder) > 0 {
			b.WriteString(header("truncated"))
			if len(answers) > 1 && len(a.Words) == 1 && a.Word == a.Words[0] {
				// A single word's block among several: its next page is
				// the call's, and narrowing is the several-word block's
				// to offer.
				b.WriteString(nextPageLine(remainder, page, s.Call, printed))
			} else {
				b.WriteString(truncatedLines(remainder, page, s.Call, printed))
			}
		}

		// `## truncated` already tells a caller how to narrow the
		// same question. Nothing told it how to switch to a different
		// one, and a zero-result answer carried no direction at all.
		// Only emitted when there is something to show — TryNext is
		// populated exclusively from evidence in the index
		// (query.Suggest), never a fixed list.
		if len(a.Matches) == 0 && len(a.TryNext) > 0 {
			b.WriteString(header("try next"))
			for _, line := range a.TryNext {
				fmt.Fprintf(&b, "%s\n", line)
			}
		}
		// A single word's own block among several, with results, is
		// what gives way when the page is over pageBudget.
		single := len(answers) > 1 && len(a.Words) == 1 && a.Word == a.Words[0] && len(a.Matches) > 0
		spans = append(spans, span{blockStart, b.Len(), a.Word, single})
	}

	if len(s.Sources) > 0 && page == 1 {
		b.WriteString("\n## source\n")
		b.WriteString(sourceSection(s.Sources, s.Call.Words))
	}

	if s.TopOutline != nil && page == 1 {
		b.WriteString(outlineSection(s.TopOutline))
	}

	if s.File != nil && page == 1 {
		fmt.Fprintf(&b, "\n## file: %s\n", s.File.Path)
		for i, l := range s.File.Lines {
			fmt.Fprintf(&b, "%4d  %s\n", i+1, l)
		}
	}

	if len(s.Warnings) > 0 || len(s.Notices) > 0 || len(s.Exclusions) > 0 {
		b.WriteString("\n## warnings\n")
		for _, w := range s.Warnings {
			fmt.Fprintf(&b, "unparsed: %s\n", w)
		}
		for _, n := range s.Notices {
			fmt.Fprintf(&b, "%s\n", n)
		}
		if len(s.Exclusions) > 0 {
			fmt.Fprintf(&b, "active exclusions: %s\n", strings.Join(s.Exclusions, ", "))
		}
	}

	return withinPageBudget(b.String(), func() (cut [][2]int, words []string) {
		for i := len(spans) - 1; i >= 0; i-- {
			if spans[i].droppable {
				cut = append(cut, [2]int{spans[i].start, spans[i].end})
				words = append(words, spans[i].word)
			}
		}
		return cut, words
	}, s.Call)
}

// pageBudget bounds a whole page: past it, the single
// words' own blocks give way, the last word first, to what the words
// found together, the directory block, ## file, ## outline and ##
// source.
const pageBudget = 10000

// withinPageBudget drops the droppable blocks of page, last first, until
// it is within pageBudget, and says where the dropped words' blocks went.
func withinPageBudget(page string, droppable func() ([][2]int, []string), call Call) string {
	if len(page) <= pageBudget {
		return page
	}
	cuts, words := droppable()
	removed := 0
	var gone []string
	at := -1
	for i, c := range cuts {
		if len(page)-removed <= pageBudget {
			break
		}
		removed += c[1] - c[0]
		gone = append(gone, words[i])
		at = i
	}
	if at < 0 {
		return page
	}
	cut := cuts[:at+1]
	var b strings.Builder
	prev := 0
	// cuts run last block first; walk them in page order.
	for i := len(cut) - 1; i >= 0; i-- {
		b.WriteString(page[prev:cut[i][0]])
		prev = cut[i][1]
		if i == len(cut)-1 {
			names := make([]string, len(gone))
			for j := range gone {
				names[j] = quote(gone[len(gone)-1-j])
			}
			fmt.Fprintf(&b, "\n## not shown: %s\nthe page is full; one word alone: %s\n", strings.Join(names, ", "), Call{Query: call.Query, Words: []string{gone[len(gone)-1]}}.Command(call.Query, 1))
		}
	}
	b.WriteString(page[prev:])
	return b.String()
}

// anyNowhere reports whether a word of the call was found nowhere: in
// no name, doc comment or path, and, where its text was searched, in no
// file's text either.
func anyNowhere(answers []WordAnswer) bool {
	for _, a := range answers {
		if a.Word != "" && len(a.Counts) == 0 && len(a.Matches) == 0 && a.TextFiles == 0 {
			return true
		}
	}
	return false
}

// filesLine renders a path-shaped word's files: the indexed files whose
// path ends with it, or that none does.
func filesLine(a WordAnswer) string {
	if len(a.Files) == 0 && a.FilesNamed {
		return fmt.Sprintf("files: no directory or file in the %d files' paths is named %s\n", a.FilesSearched, a.Word)
	}
	if len(a.Files) == 0 {
		return fmt.Sprintf("files: no path of the %d files indexed ends in %s\n", a.FilesSearched, a.Word)
	}
	shown := a.Files
	if len(shown) > maxFiles {
		shown = shown[:maxFiles]
	}
	more := ""
	if n := len(a.Files) - len(shown); n > 0 {
		more = fmt.Sprintf(" | +%d more", n)
	}
	return fmt.Sprintf("files: %s%s\n", strings.Join(shown, " | "), more)
}

// maxFiles bounds the paths a files: line names.
const maxFiles = 8

// textLines renders where a none: word occurs in the files' text: that
// it occurs in none of them, or the files it is in and its first
// sites.
func textLines(a WordAnswer) string {
	if a.TextOutsideCode {
		if a.TextFiles == 0 {
			return fmt.Sprintf("text outside the code: in none of the %d files that declare nothing\n", a.TextSearched)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "text outside the code: in %d of the %d files that declare nothing:\n", a.TextFiles, a.TextSearched)
		for _, t := range a.Text {
			fmt.Fprintf(&b, "    %s\n", t)
		}
		if more := a.TextFiles - len(a.Text); more > 0 {
			fmt.Fprintf(&b, "    +%d more files\n", more)
		}
		return b.String()
	}
	if a.TextFiles == 0 && len(a.Matches) == 0 {
		return fmt.Sprintf("text: nor is it in the text of any of the %d files indexed\n", a.TextSearched)
	}
	if a.TextFiles == 0 {
		return fmt.Sprintf("text: in the text of none of the %d files indexed\n", a.TextSearched)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "text: in the text of %d of the %d files indexed:\n", a.TextFiles, a.TextSearched)
	for _, t := range a.Text {
		fmt.Fprintf(&b, "    %s\n", t)
	}
	if more := a.TextFiles - len(a.Text); more > 0 {
		fmt.Fprintf(&b, "    +%d more files\n", more)
	}
	return b.String()
}

// nextPageLine is truncatedLines' first line alone: the page, the count
// left, and the next page's command, once per page like every command.
func nextPageLine(remainder []entry.Entry, page int, call Call, printed map[string]bool) string {
	c := call.Command(call.Query, page+1)
	if printed[c] {
		c = "as above"
	}
	printed[c] = true
	return fmt.Sprintf("page %d, %d more: %s\n", page, len(remainder), c)
}

// narrowerShare is the share of the index, in percent, past which a
// word's block names the narrower words that carry it.
const narrowerShare = 1

// narrowerLine names, for a word of one's own answer that matches more
// than narrowerShare percent of the index, the longer name parts that
// begin with it, most entries first, with how many entries each names.
// "" for a rarer word, or one no longer part carries.
func narrowerLine(a WordAnswer, symbols int) string {
	if len(a.Words) != 1 || a.Word != a.Words[0] || symbols == 0 || len(a.Matches)*100 <= symbols*narrowerShare {
		return ""
	}
	w := strings.ToLower(a.Word)
	counts := make(map[string]int)
	for _, e := range a.Matches {
		seen := make(map[string]bool)
		for _, part := range nameParts(e.Name) {
			lp := strings.ToLower(part)
			if lp != w && strings.HasPrefix(lp, w) && !seen[lp] {
				seen[lp] = true
				counts[lp]++
			}
		}
	}
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range counts {
		if v >= 2 {
			list = append(list, kv{k, v})
		}
	}
	if len(list) == 0 {
		return ""
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	if len(list) > 6 {
		list = list[:6]
	}
	parts := make([]string, len(list))
	for i, x := range list {
		parts[i] = fmt.Sprintf("%s %d", x.k, x.v)
	}
	return fmt.Sprintf("narrower: %s\n", strings.Join(parts, " | "))
}

// nameParts splits a name into its parts at underscores and at the
// joins of camelCase.
func nameParts(name string) []string {
	var parts []string
	start := 0
	rs := []rune(name)
	for i := 1; i <= len(rs); i++ {
		if i == len(rs) || rs[i] == '_' || (unicode.IsUpper(rs[i]) && !unicode.IsUpper(rs[i-1])) {
			if p := strings.Trim(string(rs[start:i]), "_"); p != "" {
				parts = append(parts, p)
			}
			start = i
		}
	}
	return parts
}

// entryKey identifies an entry across the words of one answer.
func entryKey(e entry.Entry) string {
	return e.Project + "\x00" + e.Path + "\x00" + e.Kind + "\x00" + e.Name + "\x00" + strconv.Itoa(e.Line)
}

// resultLine renders one result. line prints whenever the entry has one
// (a generic file entry addresses no specific line — absence is
// the correct encoding, not a placeholder), as the declaration's whole
// range — line:19-62, or line:19 for a one-liner
// (entry.Entry.LineRange is the one definition of that form, shared
// with --query's matching). project, ext and lang each
// print only when they discriminate: project only across more
// than one project; ext only when it is not
// recoverable from lang — either lang is unknown, so ext is all there
// is, or lang is known but was observed with more than one extension
// (extVaries); lang only when more than one known language is actually
// present (showLang), the same "costs a line, so only when it varies"
// treatment project already gets — printing lang unconditionally would
// make "lang:go" redundant noise on every line of an all-Go repository,
// exactly what this section exists to avoid. A language position prints
// only when it does not repeat the path's own directory,
// by the same rule.
func resultLine(e entry.Entry, words []string, showProject, showLang bool, extVaries map[string]bool) string {
	return resultLineIn(e, words, showProject, showLang, extVaries, false)
}

// resultLineIn is resultLine in the full form, or, when short, in the
// short form a page falls back to for an entry that does not fit what
// is left of it: members by name and range without their call sites,
// callers: and calls: as counts.
func resultLineIn(e entry.Entry, words []string, showProject, showLang bool, extVaries map[string]bool, short bool) string {
	var line strings.Builder
	fmt.Fprintf(&line, "name:%s kind:%s path:%s", quote(e.Name), quote(e.Kind), quote(e.Path))
	if r := e.LineRange(); r != "" {
		fmt.Fprintf(&line, " line:%s", r)
	}
	if showProject && e.Project != "" {
		// A project is held by its path but shown by its
		// last name only: project:util
		// for services/a/util. --query project: takes either.
		fmt.Fprintf(&line, " project:%s", quote(path.Base(e.Project)))
	}
	if e.Ext != "" && (e.Lang == "" || extVaries[e.Lang]) {
		fmt.Fprintf(&line, " ext:%s", quote(e.Ext))
	}
	if showLang && e.Lang != "" {
		fmt.Fprintf(&line, " lang:%s", quote(e.Lang))
	}
	// Exported is the overwhelming default and is never printed, the same
	// way an absent language position is not filled with a placeholder
	// — the reader assumes exported unless told otherwise, driven by
	// Exported, not by comparing Scope's displayed word
	// against a fixed value. Only the informative case (this declaration
	// cannot be reused outside its own module) costs a line's worth of
	// bytes, printed in whatever word the language module chose.
	if !e.Exported {
		fmt.Fprintf(&line, " scope:%s", quote(e.Scope))
	}
	// Test is the same "only the informative case costs a line" rule as
	// scope above: production is the overwhelming default, so test:true
	// prints and test:false never does — the fact
	// a caller needs to tell a test's declarations apart from production
	// code's, now that both are indexed.
	if e.Test {
		line.WriteString(" test:true")
	}
	// Size and DeclCount are facts about the file, not the declaration
	// (entry.Entry's own doc comment), so only a Kind==KindFile result
	// carries them: size: always, since a file result is the one kind
	// with no line: range and the caller's next move is to read it
	// whole or not; declarations: when the file holds
	// enough of them to be worth narrowing with --query rather than
	// opening blind.
	if e.Kind == entry.KindFile {
		fmt.Fprintf(&line, " size:%d", e.Size)
		if e.DeclCount > declCountThreshold {
			fmt.Fprintf(&line, " declarations:%d", e.DeclCount)
		}
	}
	for _, pos := range e.Position {
		// The same "only when it discriminates" test the attributes above
		// pass, applied to the language positions for the first time.
		// Go's module is
		// path.Dir of the entry's own path, so it repeats, verbatim, a
		// part of the line the reader has already been given. A position
		// that says something the line does not already say still
		// prints; --query module:... is unaffected, since the index
		// keeps what the extractor emitted either way.
		if pos.Value == path.Dir(e.Path) {
			continue
		}
		fmt.Fprintf(&line, " %s:%s", pos.Name, quote(pos.Value))
	}
	line.WriteByte('\n')
	// The declaration's own line prints first — it is what lets
	// a caller discard a candidate without opening the file at all
	// ("struct X {" vs "v := X.New" answer the same name search
	// differently, and neither kind nor Doc distinguishes them) — then
	// Doc, which says what the declaration is for rather than what it
	// looks like. Both print when both are present.
	if e.LineText != "" {
		fmt.Fprintf(&line, "  %s\n", e.LineText)
	}
	if d := docLine(e, words); d != "" {
		fmt.Fprintf(&line, "  %s\n", d)
	}
	// Where the name is called, after what it is and
	// what it is for: the sites the caller would otherwise grep for
	// as places to open,
	// bounded, the rest a count. The label is the attribute --query
	// takes (callers:), and each site is the value it matches.
	// Each site carries its own line (Text) and, since test files are
	// indexed too, the sites this now lists include the tests.
	if m := membersLine(e.Members, e.Kind == entry.KindFile, short); m != "" {
		line.WriteString(m)
	}
	line.WriteString(implementersLine(e.Implementers))
	if short {
		line.WriteString(callersCount(e.Callers, e.CallersElsewhere))
		line.WriteString(callsCount(e))
		return line.String()
	}
	if c := callersLine(e.Callers, e.CallersElsewhere); c != "" {
		line.WriteString(c)
	}
	// What the body calls, after who calls it: the
	// declarations the call sites inside this one reach, each as the
	// result line that finds it, so the next step of a thread is on
	// the page in the shape find and --query take, before the body is
	// opened.
	line.WriteString(callsLine(e))
	return line.String()
}

// maxMembers bounds how many of a declaration's members its members:
// line names; the rest are a count.
const maxMembers = 20

// maxMemberSites bounds how many outside call sites a member carries.
const maxMemberSites = 2

// membersLine renders a declaration's members on one
// line, name and range each, in source order: what the reader would
// open the file for to see the shape of a type before reading any of
// it, with the range to read one member alone. "" when it has none.
//
// A file's members are its outline, labelled so.
func membersLine(members []entry.Entry, file, short bool) string {
	if len(members) == 0 {
		return ""
	}
	shown := members
	if len(shown) > maxMembers {
		shown = shown[:maxMembers]
	}
	parts := make([]string, len(shown))
	for i, m := range shown {
		parts[i] = m.Name + " " + m.LineRange()
		// A member's call sites outside its type's directory, up to
		// maxMemberSites.
		if len(m.Callers) > 0 && !file && !short {
			var sites []string
			for j, c := range m.Callers {
				if j == maxMemberSites {
					sites = append(sites, fmt.Sprintf("+%d", len(m.Callers)-j))
					break
				}
				sites = append(sites, c.Place())
			}
			parts[i] += " ← " + strings.Join(sites, ", ")
		}
	}
	label := "members"
	if file {
		label = "outline"
	}
	head := "  " + label + ": "
	if !file {
		// A type's members take at most a page's share of the byte
		// budget, in source order while they fit, the first always.
		parts = withinBytes(head, parts, len(members), byteBudget/PageSize)
	}
	line := head + strings.Join(parts, " | ")
	if more := len(members) - len(parts); more > 0 {
		line += fmt.Sprintf(" | +%d more", more)
	}
	return line + "\n"
}

// withinBytes is the first of parts, at least one, whose line — head,
// the parts joined by " | " and, when some of the total are left out,
// the " | +N more" that says so — is within limit bytes.
func withinBytes(head string, parts []string, total, limit int) []string {
	size := len(head)
	for i, p := range parts {
		add := len(p)
		if i > 0 {
			add += len(" | ")
		}
		more := 0
		if total-(i+1) > 0 {
			more = len(fmt.Sprintf(" | +%d more", total-(i+1)))
		}
		if i > 0 && size+add+more > limit {
			return parts[:i]
		}
		size += add
	}
	return parts
}

// callersCount is callers: as the counts alone: the sites of the
// declaration's own, then those of the name elsewhere; "" when there
// are none.
func callersCount(calls []entry.Call, elsewhere int) string {
	if len(calls) == 0 && elsewhere == 0 {
		return ""
	}
	if elsewhere == 0 {
		return fmt.Sprintf("  callers: %d\n", len(calls))
	}
	return fmt.Sprintf("  callers: %d; %d of the name elsewhere\n", len(calls), elsewhere)
}

// callsCount is calls: as the count of the names the body calls that
// the index places; "" when there are none.
func callsCount(e entry.Entry) string {
	if len(e.Calls) == 0 {
		return ""
	}
	return fmt.Sprintf("  calls: %d\n", len(e.Calls)+e.CallsMore)
}

// maxImplementers bounds how many types an implemented by: line names.
const maxImplementers = 8

// implementersLine renders an interface's implementers
// on one line, each as its name and the place it is declared, the rest
// a count; "" when there are none.
func implementersLine(types []entry.Entry) string {
	if len(types) == 0 {
		return ""
	}
	shown := types
	if len(shown) > maxImplementers {
		shown = shown[:maxImplementers]
	}
	parts := make([]string, len(shown))
	for i, t := range shown {
		parts[i] = fmt.Sprintf("%s %s:%s", t.Name, t.Path, t.LineRange())
	}
	line := "  implemented by: " + strings.Join(parts, " | ")
	if more := len(types) - len(shown); more > 0 {
		line += fmt.Sprintf(" | +%d more", more)
	}
	return line + "\n"
}

// callsLine renders calls: as a small block — one callee a line as
// name:X path:P line:A-B, at most maxCallees of them (query.calleesOf),
// then a count of the names not placed; "" when the body calls nothing
// the index can place.
func callsLine(e entry.Entry) string {
	if len(e.Calls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("  calls:\n")
	for _, c := range e.Calls {
		fmt.Fprintf(&b, "    name:%s path:%s", quote(c.Name), quote(c.Path))
		if c.Line != "" {
			fmt.Fprintf(&b, " line:%s", c.Line)
		}
		b.WriteByte('\n')
	}
	if e.CallsMore > 0 {
		fmt.Fprintf(&b, "    +%d more names\n", e.CallsMore)
	}
	return b.String()
}

// callersLine renders callers: as a small block, one site a line —
// path:line: the call's own text, at most maxCallers of them, likeliest
// first (query.orderCallers), then a count of the rest; "" when there
// are none, so the section is omitted like any other absent attribute.
// One site a line, not one line of path:line pairs (the original
// shape), because a site carries the call's
// own text, the same fact a grep of the name returns and a bare site
// does not — a line long enough to hold that for five sites is not one
// line any reader would rather have compressed.
//
// calls are the sites attributed to the declaration
// (query.attributeCallers); elsewhere is how many sites of the name were
// not, printed as one count — under the list, or alone when no site is
// this declaration's own — so a name declared in many places says how
// many sites it has without spending five lines on other declarations'.
//
// A site where the name is selected but
// not called — a field read or set, its address taken, a constant or
// variable referred to — is a use, and prints under uses: the same way,
// after the calls; a field or constant has only uses, a function only
// calls, and each block is capped on its own.
func callersLine(calls []entry.Call, elsewhere int) string {
	if len(calls) == 0 && elsewhere == 0 {
		return ""
	}
	if len(calls) == 0 {
		return fmt.Sprintf("  callers: none of its own; %d of the name elsewhere\n", elsewhere)
	}
	var b strings.Builder
	b.WriteString(sitesBlock("callers", calls, false))
	b.WriteString(sitesBlock("uses", calls, true))
	if elsewhere > 0 {
		fmt.Fprintf(&b, "    +%d of the name elsewhere\n", elsewhere)
	}
	return b.String()
}

// sitesBlock renders the sites of calls whose Use is use under header,
// one a line, at most maxCallers of them then a count of the rest; ""
// when there are none. The code's sites come first:
// they are where the name is used, and a test's line often repeats one
// of them. Test sites fill the lines the code's leave.
func sitesBlock(header string, calls []entry.Call, use bool) string {
	var code, tests []entry.Call
	for _, c := range calls {
		if c.Use != use {
			continue
		}
		if c.Test {
			tests = append(tests, c)
		} else {
			code = append(code, c)
		}
	}
	shown, counted := code, len(tests)
	if room := maxCallers - len(code); room > 0 {
		n := min(room, len(tests))
		shown, counted = append(code[:len(code):len(code)], tests[:n]...), len(tests)-n
	}
	if len(shown) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  %s:\n", header)
	for i, c := range shown {
		if i == maxCallers {
			fmt.Fprintf(&b, "    +%d more\n", len(shown)-i)
			break
		}
		if c.In != "" {
			fmt.Fprintf(&b, "    %s in %s: %s\n", c.Place(), c.In, c.Text)
			continue
		}
		fmt.Fprintf(&b, "    %s: %s\n", c.Place(), c.Text)
	}
	if counted > 0 {
		fmt.Fprintf(&b, "    +%d in tests\n", counted)
	}
	return b.String()
}

// docLine is the line of e's documentation a result prints:
// the one that carries the most of words, the first line when
// none carries any.
func docLine(e entry.Entry, words []string) string {
	text := e.DocText
	if text == "" {
		return e.Doc
	}
	best, bestN := e.Doc, 0
	for _, l := range strings.Split(text, "\n") {
		ll, n := strings.ToLower(l), 0
		for _, w := range words {
			if w != "" && strings.Contains(ll, strings.ToLower(w)) {
				n++
			}
		}
		if n > bestN {
			best, bestN = strings.TrimSpace(l), n
		}
	}
	return best
}

// countsLine says how many entries each of several ranked words matched
// on its own — "none" for a word that matched nothing.
func countsLine(words []string, counts []int) string {
	parts := make([]string, len(words))
	for i, w := range words {
		if counts[i] == 0 {
			parts[i] = quote(w) + " none"
			continue
		}
		parts[i] = fmt.Sprintf("%s %d", quote(w), counts[i])
	}
	return "entries per word: " + strings.Join(parts, " | ") + "\n"
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t") {
		return "'" + s + "'"
	}
	return s
}

// fit selects the entries of page: a prefix of what the pages before
// it left, within PageSize and, once at least one result is shown,
// within byteBudget total for the answer. preambleLen is every byte the
// caller has already printed or is about to print ahead of the first
// result line — the ## index line, the optional languages: and by ext:
// lines, and the ## results header itself — not indexLine's length
// alone ("everything printed counts").
//
// A page beyond the last yields no results and no remainder, not an
// error — the caller asked to see further than there is anything to
// see.
func fit(matches []entry.Entry, showProject, showLang bool, extVaries map[string]bool, preambleLen, page int) (shown, remainder []entry.Entry) {
	return fitShare(matches, nil, showProject, showLang, extVaries, preambleLen, page, 1)
}

// fitShare is fit for one of share words sharing one page:
// each gets its share of the results and of the byte budget,
// never fewer than minShareResults results or minShareBudget bytes, so a
// six-word call costs about what a one-word call does.
//
// Page N holds what comes after page N-1's last result.
// Until now page N began at entry (N-1)*PageSize whatever the pages
// before it had fitted, and the byte budget fits fewer than PageSize
// results whenever their lines are long. Every result is now on exactly one page; the page a
// result is on is found by fitting the pages before it, the same
// fitting that printed them.
func fitShare(matches []entry.Entry, words []string, showProject, showLang bool, extVaries map[string]bool, preambleLen, page, share int) (shown, remainder []entry.Entry) {
	shown, _, remainder = fitForms(matches, words, showProject, showLang, extVaries, preambleLen, page, share)
	return shown, remainder
}

// fitForms is fitShare that also says, for each shown entry, whether the
// page prints it in the short form: the form chosen while fitting is the
// form printed, and matches is not touched.
func fitForms(matches []entry.Entry, words []string, showProject, showLang bool, extVaries map[string]bool, preambleLen, page, share int) (shown []entry.Entry, short []bool, remainder []entry.Entry) {
	limit, budget := max(PageSize/share, minShareResults), max(byteBudget/share, minShareBudget)
	start := 0
	for p := 1; ; p++ {
		if start >= len(matches) {
			return nil, nil, nil
		}
		forms := fitCount(matches[start:], words, showProject, showLang, extVaries, preambleLen, limit, budget)
		if p == page {
			return matches[start : start+len(forms)], forms, matches[start+len(forms):]
		}
		start += len(forms)
	}
}

// fitCount is how many of matches, from the first, one page holds — the
// length of what it returns — at most limit, and within budget once one
// is shown: so at least one while there is one, and a walk over pages
// always moves. Each element says whether that entry is printed in the
// short form: an entry whose full line does not fit what is left of
// the budget is fitted again short, and the page ends only when that
// does not fit either. The first entry is always printed, in full.
func fitCount(matches []entry.Entry, words []string, showProject, showLang bool, extVaries map[string]bool, preambleLen, limit, budget int) []bool {
	total := preambleLen
	var forms []bool
	for i, e := range matches {
		if i >= limit {
			break
		}
		line := resultLine(e, words, showProject, showLang, extVaries)
		if i > 0 && total+len(line) > budget {
			line = resultLineIn(e, words, showProject, showLang, extVaries, true)
			if total+len(line) > budget {
				break
			}
			forms = append(forms, true)
		} else {
			forms = append(forms, false)
		}
		total += len(line)
	}
	return forms
}

// Call is the find call an answer is for, as typed:
// --query's value, and the words after find. Every command an answer
// prints for the caller to type back — the next page, a narrowing — is
// composed from it in the one grammar, options before find and the
// words after, so it can be pasted as it stands.
type Call struct {
	Query string
	Words []string
}

// Command renders this call with query in place of its own --query and
// page in place of its own --page.
func (c Call) Command(query string, page int) string {
	parts := []string{"giraffe"}
	if query != "" {
		parts = append(parts, "--query", ShellWord(query))
	}
	if page > 1 {
		parts = append(parts, "--page", strconv.Itoa(page))
	}
	parts = append(parts, "find")
	for _, w := range c.Words {
		parts = append(parts, ShellWord(w))
	}
	return strings.Join(parts, " ")
}

// narrowed is this call's --query with its path: values replaced by
// dir — a directory every remaining result already lies in, so the
// narrowed query holds what the wider one held there and nothing more.
func (c Call) narrowed(dir string) string {
	var kept []string
	for _, tok := range queryTokens(c.Query) {
		if !strings.HasPrefix(tok, "path:") {
			kept = append(kept, tok)
		}
	}
	kept = append(kept, "path:"+dir)
	return strings.Join(kept, " ")
}

// queryTokens splits a --query value the way query.Parse does: on
// spaces, a value in single quotes kept whole.
func queryTokens(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			inQuote = !inQuote
			cur.WriteByte(c)
		case c == ' ' && !inQuote:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// ShellWord quotes s for a POSIX shell when it needs it, so a printed
// command pastes as it stands.
func ShellWord(s string) string {
	if s == "" {
		return "''"
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:=+@%,", r)) {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}

// truncatedLines reports the current page's position and the remaining
// count, then the commands to type next, each pasteable as it stands
// ("a bare count does not tell the caller what to do next";
// "page X" in the unit --page takes, and the count left,
// exact — the pages left are not, since a page holds what its budget
// fits (fitShare);
// every command giraffe prints is in its grammar): the next page, and
// the same call narrowed to each of the directories holding most of
// the remainder — path: is what --query narrows by.
// Files at the root have no directory to narrow to, so "." is not
// offered.
//
// A command already printed on the page (every word's answer is the one
// call, so its next page and its narrowings are the same commands) is
// not printed again: the line keeps its count and says the command is
// above.
func truncatedLines(remainder []entry.Entry, page int, call Call, printed map[string]bool) string {
	counts := make(map[string]int)
	for _, e := range remainder {
		if d := path.Dir(e.Path); d != "." {
			counts[d]++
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
	if len(dirs) > narrowByN {
		dirs = dirs[:narrowByN]
	}

	var b strings.Builder
	command := func(c string) string {
		if printed[c] {
			return "as above"
		}
		printed[c] = true
		return c
	}
	fmt.Fprintf(&b, "page %d, %d more: %s\n", page, len(remainder), command(call.Command(call.Query, page+1)))
	for _, d := range dirs {
		fmt.Fprintf(&b, "%d in %s: %s\n", counts[d], d, command(call.Command(call.narrowed(d), 1)))
	}
	return b.String()
}
