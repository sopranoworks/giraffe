// Package output renders one giraffe find answer: section-headed plain
// text, sections omitted when empty.
package output

import (
	"fmt"
	"iter"
	"path"
	"sort"
	"strings"

	"giraffe/internal/entry"
)

const (
	// PageSize is how many results a page holds at most ( "8
	// results"); a --page is that many entries into the ranking, and the
	// window a caller enriches before printing (main attaches callers
	// to exactly the page's entries) is this wide.
	PageSize   = 8
	byteBudget = 2000
	narrowByN  = 3 // how many groups the truncated section suggests narrowing by

	// declCountThreshold gates declarations: on a file result
	//: a caller deciding whether to open the file or narrow
	// it first with --query wants to know when it holds unusually many,
	// and only then.
	//
	// size: has no threshold any more.  set one at 100,000
	// bytes;
	// while the decision it exists for — cat the file, or sed the range
	// a result line names — is one every file result faces. So every
	// file result carries it: " size:6837" is ten bytes or so, on file
	// entries only, against a 2,000-byte page.
	declCountThreshold = 40

	// sourceBudget bounds the ## source section the way byteBudget bounds
	// the answer: a declaration's own text, printed
	// under the result that named it exactly, is re-read on every later
	// turn of the caller's like anything else giraffe prints, so it gets
	// a budget of its own rather than a share of the page's. Past it,
	// the section says how many lines remain and the sed that prints
	// them.
	sourceBudget = 1500

	// maxCallers bounds how many call sites a result's callers: block
	// and a ## source header name (extended by
	// own site text): bounded because a list of eighty is not
	// read, not to save bytes — the remainder is a count. Five: the
	// sites query.orderCallers puts first are the ones whose qualifier
	// names the declaration's own type; five leaves room for a name with a few real
	// callers to show all of them.
	maxCallers = 5
)

// Source is one declaration's own text, read from disk by the caller
// for a result whose name is exactly the search word:
// Lines are the entry's Line through EndLine, verbatim. output does not
// read files itself; it renders what it is given, as with everything
// else on the page.
type Source struct {
	Entry entry.Entry
	Lines []string
}

// Summary is the evidence carried on the always-present ## index line: it
// is what the caller pastes into a report to show the command actually
// ran, so it is whole-index totals, not counts scoped to one query. Dispatched is the
// one field that is specific to this invocation (how much work this run
// actually did) — named for exactly what it counts:
// files sent through lang.Extract this run, not files actually read.
// Since  the two are different numbers (a file the
// generic module handles is dispatched without ever being opened), and
// "Reparsed" claimed the second when it always meant the first.
type Summary struct {
	Commit   string
	Symbols  int
	Packages int
	// UndocumentedExported and UndocumentedPackage report the
	// quality measure separately by scope: one
	// mixed count reads as a regression the moment unexported
	// declarations — documented far less consistently — join the index,
	// when the exported figure (what  actually governs) has not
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
	// Languages and ByExt are the two ## index breakdowns:
	// what turns "0 symbols" into "go 0 | unknown 181099" for a
	// repository giraffe cannot extract from at all, plus the raw
	// extension counts underneath it — a fact requiring no judgement,
	// unlike the guess an extension-to-language table would encode.
	// Pre-rendered here, not left as raw counts, so Format stays a pure
	// renderer.
	Languages  string
	ByExt      string
	Warnings   []string // parse failures; rendered "unparsed: ..."
	Notices    []string // other non-fatal cautions (e.g. an unignored local cache); rendered as-is
	Exclusions []string
	// TryNext is a short, evidence-backed direction offered only when a
	// find call returned zero results ( fan-out;  third
	// question is browsing, but an empty vocabulary search has to say
	// what to try instead). Never fabricated: populated only from
	// something actually observed in the index (query.Suggest).
	TryNext []string
	// Sources is the declaration text of the results whose name is
	// exactly the search word, in rank order, read by the caller
	// — rendered as ## source on page 1, within
	// sourceBudget. Empty for a browse, a later page, or a word no name
	// equals: the section is then omitted like any other empty one.
	Sources []Source
	// Seen is what the caller's session has already been shown of this
	// answer's state lines (StateLines) — : FormatFrom omits
	// a state line it holds, and the ## index or ## warnings header with
	// it when nothing in that section is left. Empty (the zero value)
	// prints everything, as every call did before . Which lines a
	// session has seen is the caller's to know (internal/session); this
	// package only renders what it is told.
	Seen []string
}

// Summarize computes a Summary from the full current entry set and the
// stats of the Refresh that produced it. knownLanguages names every
// language this build could possibly report (a registered extractor's
// own name, or a name an operator assigned via index.LoadExtensions —
// its own file since , .giraffe/exclude before it —
// from every root) — used only to give the ## index breakdown visibility
// into a known language with zero matches ("go 0, unknown
// 181099" for  is accurate precisely because Go is known
// and genuinely absent). A plain list of opaque names, the same
// treatment Kind and Scope values already get — this
// package still never imports the lang package itself.
func Summarize(entries iter.Seq[entry.Entry], commit string, dispatched int, warnings, notices, exclusions, knownLanguages []string) Summary {
	projects := make(map[string]bool)
	positions := make(map[string]bool)
	languages := make(map[string]bool) // known langs only — see ShowLang
	extsByLang := make(map[string]map[string]bool)
	var undocExported, undocPackage, symbols int
	langCounts := make(map[string]int, len(knownLanguages)+1)
	for _, l := range knownLanguages {
		langCounts[l] = 0 // seeded so a known language with no matches still reads as "0", not absent
	}
	extCounts := make(map[string]int)
	// One pass over the whole entry set computes every whole-index total
	// wants on the ## index line (entries stream lazily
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
		if e.Lang != "" {
			languages[e.Lang] = true
			if extsByLang[e.Lang] == nil {
				extsByLang[e.Lang] = make(map[string]bool)
			}
			extsByLang[e.Lang][e.Ext] = true
		}
		// A file entry is not a declaration  governs;
		// counting its always-empty Doc would inflate "undocumented
		// exported" with something that was never meant to carry
		// documentation, undermining the accuracy  just fixed.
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
		Warnings:             warnings,
		Notices:              notices,
		Exclusions:           exclusions,
	}
}

// maxBreakdownShown caps how many buckets ## index names outright in
// either breakdown line ("keep the line readable — it is
// pasted into every report"), the same response-budget instinct
// already applies to a result line, extended here to a summary line
// for a repository with many languages or many extensions at once
// (" 'cap at 6 with a +N tail' is a reasonable precedent").
const maxBreakdownShown = 6

// unknownLang labels, in the ## index breakdown only, the bucket of
// entries with no known language (Lang == ""). Display text, never an
// attribute value: querying lang:unknown matches nothing, since no
// entry's Lang is ever literally "unknown" (absence is
// encoded by "", not a placeholder string).
const unknownLang = "unknown"

// noExt labels, in the ## index by-ext breakdown only, the bucket of
// files with no extension at all (Ext == "") — the known-extensionless
// files  named and internal/lang/exclude now recognises
// (Makefile, LICENSE, ...). Display text, not an attribute value, the
// same way unknownLang is not.
const noExt = "(none)"

// unknownLang and noExt labels are applied, and the "go 0, unknown
// 181099" style breakdown lines built, inline in Summarize's single
// pass over entries now (avoiding two further full scans of
// the same iterator) rather than in their own functions ranging over a
// materialized slice a second and third time — see Summarize.

// breakdownLine renders a counts map as "key N | key N | ... | +M more"
// (pipe-separated, matching  own worked example),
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
// ; 1-indexed, page 1 is the top of the ranking). A page
// beyond the last is not an error — it renders like a query with nothing
// left to show, the same as `page` being out of range for any other
// paginated listing.
//
// own history:  shipped --offset, a count of entries to
// skip — a unit that matched nothing giraffe ever displays, so a caller
// who had just been shown "353 more" had to invent the arithmetic to turn
// that into a number to type.  replaces it outright (
// named it disposable: "it shipped  ago and
// nothing depends on it" — confirmed here: grep for --offset outside
// output.go/main.go/main_test.go before this change found nothing).
// `--page` is the unit `## truncated` now displays (see truncatedLine),
// so the number a caller reads is the number they type — no multiply,
// no second flag to learn. page and pageSize convert to fit's own
// count-based offset right here, once, rather than teaching fit a second
// unit — fit already had exactly the right primitive (skip N entries),
// it was only ever reachable through the wrong-unit flag.
func FormatFrom(s Summary, matches []entry.Entry, page int) string {
	if page < 1 {
		page = 1
	}
	totalPages := pageCount(len(matches))
	offset := (page - 1) * PageSize

	var b strings.Builder

	// The ## index block prints what the session has not seen of it
	//: all of it on a session's first call, a line that
	// changed after — the first line moves when the commit or the
	// counts do — and nothing once nothing has. Without a session
	// (Seen empty) it prints whole, as  first specified.
	if lines := unseen(indexLines(s), s.Seen); len(lines) > 0 {
		section(&b, "## index")
		writeLines(&b, lines)
	}

	// the byte budget is a safety limit, and a safety limit
	// with exceptions is not one. Everything printed ahead of ## results
	// counts against it — b.Len() at this point is exactly that: the
	// "## index" header, the index line, and (when present) the
	// languages: and by-ext: lines, none of which fit's own preambleLen
	// used to see. The "## results" header itself is also printed, but
	// only once shown turns out non-empty, so its length is added here
	// too, conditional on there being anything to show.
	preambleLen := b.Len()
	if len(matches) > 0 {
		preambleLen += sectionLen(&b, "## results")
	}
	shown, remainder := fit(matches, s.ShowProject, s.ShowLang, s.ExtVaries, preambleLen, offset)

	if len(shown) > 0 {
		section(&b, "## results")
		for _, e := range shown {
			b.WriteString(resultLine(e, s.ShowProject, s.ShowLang, s.ExtVaries))
		}
	}

	if len(s.Sources) > 0 {
		section(&b, "## source")
		b.WriteString(sourceSection(s.Sources))
	}

	if len(remainder) > 0 {
		section(&b, "## truncated")
		b.WriteString(truncatedLine(remainder, page, totalPages))
		b.WriteByte('\n')
	}

	// `## truncated` already tells a caller how to narrow the same
	// question. Nothing told it how to switch to a different one, and a
	// zero-result answer carried no direction at all. Only emitted when
	// there is something to show — TryNext is populated exclusively from
	// evidence in the index (query.Suggest), never a fixed list, so an
	// unfed empty search stays silent rather than inventing advice.
	if len(matches) == 0 && len(s.TryNext) > 0 {
		section(&b, "## try next")
		writeLines(&b, s.TryNext)
	}

	// ## warnings is state too: a warning the session
	// has read once — an unparsed file, the cache not being ignored, the
	// active exclusions — is not news on the next call. A new one is,
	// and prints alone under its header.
	if lines := unseen(warningLines(s), s.Seen); len(lines) > 0 {
		section(&b, "## warnings")
		writeLines(&b, lines)
	}

	// An answer is never empty:  index line is the evidence the
	// command ran, and when a session has seen everything and there is
	// nothing else to print — a miss with no direction — it prints
	// anyway, seen or not, so that "no results" is never a blank.
	if b.Len() == 0 {
		section(&b, "## index")
		writeLines(&b, indexLines(s)[:1])
	}

	return b.String()
}

// StateLines is the part of an answer that describes the index rather
// than the query — the ## index lines and the ## warnings lines, as
// FormatFrom prints them — which a session need see only once
// . The caller records what it printed and hands it
// back as Seen next time.
func (s Summary) StateLines() []string {
	return append(indexLines(s), warningLines(s)...)
}

// indexLines renders the ## index block's lines: the index line first
// (commit, counts, the work this run did), then the languages and
// by-ext breakdowns when the index is not empty.
func indexLines(s Summary) []string {
	lines := []string{fmt.Sprintf("commit %s | symbols %d | packages %d | undocumented %d exported, %d package | dispatched %d",
		s.Commit, s.Symbols, s.Packages, s.UndocumentedExported, s.UndocumentedPackage, s.Dispatched)}
	if s.Languages != "" {
		lines = append(lines, "languages: "+s.Languages)
	}
	if s.ByExt != "" {
		lines = append(lines, "by ext:    "+s.ByExt)
	}
	return lines
}

// warningLines renders the ## warnings block's lines: parse failures
// labelled unparsed:, notices as they are (a notice is not a parse
// failure), and the active exclusions on one line.
func warningLines(s Summary) []string {
	lines := make([]string, 0, len(s.Warnings)+len(s.Notices)+1)
	for _, w := range s.Warnings {
		lines = append(lines, "unparsed: "+w)
	}
	lines = append(lines, s.Notices...)
	if len(s.Exclusions) > 0 {
		lines = append(lines, "active exclusions: "+strings.Join(s.Exclusions, ", "))
	}
	return lines
}

// unseen returns the lines of lines that seen does not hold, in order.
func unseen(lines, seen []string) []string {
	if len(seen) == 0 {
		return lines
	}
	have := make(map[string]bool, len(seen))
	for _, l := range seen {
		have[l] = true
	}
	var out []string
	for _, l := range lines {
		if !have[l] {
			out = append(out, l)
		}
	}
	return out
}

// section starts a section: a blank line between sections, none before
// the first (which, since , need not be ## index), then the
// header on its own line.
func section(b *strings.Builder, header string) {
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(header)
	b.WriteByte('\n')
}

// sectionLen is how many bytes section would write now — what the
// budget has to count for a header before it is printed.
func sectionLen(b *strings.Builder, header string) int {
	n := len(header) + 1
	if b.Len() > 0 {
		n++
	}
	return n
}

func writeLines(b *strings.Builder, lines []string) {
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
}

// resultLine renders one result. line prints whenever the entry has one
// (a generic file entry addresses no specific line,  — absence is
// the correct encoding, not a placeholder), as the declaration's whole
// range — line:19-62, or line:19 for a one-liner (
// entry.Entry.LineRange is the one definition of that form, shared
// with --query's matching). project, ext and lang each
// print only when they discriminate: project only across more
// than one project (unchanged from ); ext only when it is not
// recoverable from lang — either lang is unknown, so ext is all there
// is, or lang is known but was observed with more than one extension
// (extVaries); lang only when more than one known language is actually
// present (showLang), the same "costs a line, so only when it varies"
// treatment project already gets — printing lang unconditionally would
// make "lang:go" redundant noise on every line of an all-Go repository,
// exactly what this section exists to avoid. A language position prints
// only when it does not repeat the path's own directory
// , by the same rule.
func resultLine(e entry.Entry, showProject, showLang bool, extVaries map[string]bool) string {
	var line strings.Builder
	fmt.Fprintf(&line, "name:%s kind:%s path:%s", quote(e.Name), quote(e.Kind), quote(e.Path))
	if r := e.LineRange(); r != "" {
		fmt.Fprintf(&line, " line:%s", r)
	}
	if showProject && e.Project != "" {
		fmt.Fprintf(&line, " project:%s", quote(e.Project))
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
	// prints and test:false never does — the fact a
	// caller needs to tell a test's declarations and call sites apart
	// from production code's, now that both are indexed.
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
	if e.Doc != "" {
		fmt.Fprintf(&line, "  %s\n", e.Doc)
	}
	// Where the name is called, after what it is and
	// what it is for: the sites the caller would otherwise grep for
	// as places to open,
	// bounded, the rest a count. The label is the attribute --query
	// takes (callers:), and each site is the value it matches.
	// added each site's own line (Text) and, since test files are
	// indexed too, the sites this now lists include the tests.
	if c := callersLine(e.Callers); c != "" {
		line.WriteString(c)
	}
	return line.String()
}

// callersLine renders callers: as a small block, one site a line —
// path:line: the call's own text, at most maxCallers of them, likeliest
// first (query.orderCallers), then a count of the rest; "" when there
// are none, so the section is omitted like any other absent attribute.
// One site a line, not one line of path:line pairs ( original
// shape), because  added what  did not: the call's
// own text, the same fact a grep of the name returns and a bare site
// does not — a line long enough to hold that for five sites is not one
// line any reader would rather have compressed.
func callersLine(calls []entry.Call) string {
	if len(calls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("  callers:\n")
	for i, c := range calls {
		if i == maxCallers {
			fmt.Fprintf(&b, "    +%d more\n", len(calls)-i)
			return b.String()
		}
		fmt.Fprintf(&b, "    %s: %s\n", c.Place(), c.Text)
	}
	return b.String()
}

// sourceSection renders ## source: each Source as a header naming what
// it is (name, path and the range, paste-ready like a result line),
// its callers: line when it has one (the block is the
// answer to a name typed exactly, and where that name is called is
// part of it), and then its lines verbatim, in the order given, until
// sourceBudget is spent. The source that runs out of room ends with the count of lines
// left and the sed that prints them from where this stopped, so a
// caller who wants the rest types that rather than opening the file
// whole; nothing after it prints.
func sourceSection(sources []Source) string {
	var b strings.Builder
	for _, src := range sources {
		e := src.Entry
		fmt.Fprintf(&b, "name:%s path:%s line:%s\n", quote(e.Name), quote(e.Path), e.LineRange())
		if c := callersLine(e.Callers); c != "" {
			b.WriteString(c)
		}
		for i, l := range src.Lines {
			if b.Len()+len(l)+1 > sourceBudget {
				fmt.Fprintf(&b, "... %d more lines: sed -n '%d,%dp' %s\n", len(src.Lines)-i, e.Line+i, e.EndLine, quote(e.Path))
				return b.String()
			}
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t") {
		return "'" + s + "'"
	}
	return s
}

// pageCount reports how many --page-sized pages total matches spans, the
// nominal count FormatFrom shows in ## truncated's "page X of Y"
// : pages are sized by PageSize, the stable unit a page
// number converts to and from, even though fit's own byteBudget can
// occasionally show fewer than PageSize on one particular page — the
// caller's next --page N is still N, not something recomputed from how
// many bytes an earlier page happened to fit.
func pageCount(total int) int {
	if total == 0 {
		return 0
	}
	return (total + PageSize - 1) / PageSize
}

// fit selects a prefix of matches that stays within PageSize and, once
// at least one result is shown, within byteBudget total for the answer.
// preambleLen is every byte the caller has already printed or is about
// to print ahead of the first result line —  ## index line, the
// optional languages: and by ext: lines, and the ## results header
// itself — not indexLine's length alone ("everything printed
// counts").
//
// offset skips the first offset entries of matches before the budget is
// applied — FormatFrom's page-to-offset conversion (
// offset was  own public unit, --page is now the only
// public one). matches already carries the full ranking, so paging is a
// plain slice, not a second search. offset past the end of matches
// yields no results and no remainder, not an error — the caller asked to
// see further than there is anything to see.
func fit(matches []entry.Entry, showProject, showLang bool, extVaries map[string]bool, preambleLen, offset int) (shown, remainder []entry.Entry) {
	if offset >= len(matches) {
		return nil, nil
	}
	matches = matches[offset:]
	total := preambleLen
	for i, e := range matches {
		if i >= PageSize {
			return matches[:i], matches[i:]
		}
		line := resultLine(e, showProject, showLang, extVaries)
		if i > 0 && total+len(line) > byteBudget {
			return matches[:i], matches[i:]
		}
		total += len(line)
	}
	return matches, nil
}

// truncatedLine reports the current page's position, the remaining
// count, and a distribution to narrow by ("a bare count does not
// tell the caller what to do next"; : the count alone also
// never said *where* the shown page sits, or that the remainder has an
// order that can be walked — "page X of Y" is that, in the same unit
// --page takes). Narrows by path directory rather than language
// position, since --query only supports filtering by path and project —
// unchanged from before.
func truncatedLine(remainder []entry.Entry, page, totalPages int) string {
	counts := make(map[string]int)
	for _, e := range remainder {
		counts[path.Dir(e.Path)]++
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
	fmt.Fprintf(&b, "page %d of %d, %d more. narrow by path:", page, totalPages, len(remainder))
	for _, d := range dirs {
		fmt.Fprintf(&b, " %s (%d)", d, counts[d])
	}
	return b.String()
}
