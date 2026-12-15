// Package query parses --query and searches and ranks entries against a
// search word.
package query

import (
	"fmt"
	"iter"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// Entries is what Search, Suggest, Browse, and ValidAttributes need from
// a corpus: the full set, via
// All, and — for Search's name-based tiers — a narrowed set of entries
// whose Name could satisfy word, via Candidates, from whatever posting
// list the source keeps. This package declares the interface it needs
// rather than importing internal/index directly (Go's implicit
// interface satisfaction: *index.Store already has both methods), so
// neither package depends on the other and query stays free of any
// storage-format dependency, including bbolt's. A source with no
// narrowing structure at all can simply have Candidates return All,
// unfiltered — Search's own exact tier check is unaffected either way,
// only how much work it does to reach it.
//
// Callers is the call-site index's read side: every
// call of name the source holds, in path then line order. Nothing
// here attaches it to every entry it visits — a list is one store read
// and a decode per entry, spent on thousands of entries a broad word
// matches and eight are printed — so it is attached where it is
// looked at (WithCallers): by Search and Browse before the filter,
// when the filter has a callers: constraint, and by the caller for
// the results it prints.
type Entries interface {
	All() iter.Seq[entry.Entry]
	Candidates(word string) iter.Seq[entry.Entry]
	Callers(name string) []entry.Call
	// CallsIn is every call site recorded in the file at path, in line
	// order — a file's own calls, which calleesOf reads for the sites
	// inside one declaration. Nil when the file calls
	// nothing or is not indexed.
	CallsIn(path string) []entry.Call
}

// Slice wraps a plain []entry.Entry as an Entries source with no
// narrowing structure of its own — Candidates simply returns All,
// unfiltered. Used by tests that construct a literal entry set directly,
// and by any caller with no store to back Search/Suggest/Browse.
func Slice(entries []entry.Entry) Entries {
	return sliceEntries(entries)
}

type sliceEntries []entry.Entry

func (s sliceEntries) All() iter.Seq[entry.Entry] {
	return func(yield func(entry.Entry) bool) {
		for _, e := range s {
			if !yield(e) {
				return
			}
		}
	}
}

func (s sliceEntries) Candidates(word string) iter.Seq[entry.Entry] {
	return s.All()
}

// Callers of a literal entry set are whatever its entries were built
// carrying: a test that wants a name called constructs the entry with
// its Callers set, and this hands them back the way a store would.
func (s sliceEntries) Callers(name string) []entry.Call {
	for _, e := range s {
		if e.Name == name && len(e.Callers) > 0 {
			return e.Callers
		}
	}
	return nil
}

// CallsIn of a literal entry set is every site any entry carries that
// lies in path, in the order the entries hold them.
func (s sliceEntries) CallsIn(path string) []entry.Call {
	var out []entry.Call
	for _, e := range s {
		for _, c := range e.Callers {
			if c.Path == path {
				out = append(out, c)
			}
		}
	}
	return out
}

// Concat presents several Entries sources as one — the shape a multi-
// root search needs (one store per
// root, merged only after each is independently refreshed).
func Concat(sources ...Entries) Entries {
	return concatEntries(sources)
}

type concatEntries []Entries

func (c concatEntries) All() iter.Seq[entry.Entry] {
	return func(yield func(entry.Entry) bool) {
		for _, src := range c {
			for e := range src.All() {
				if !yield(e) {
					return
				}
			}
		}
	}
}

// CallsIn is whichever source holds the file's calls — a path lies in
// one root.
func (c concatEntries) CallsIn(path string) []entry.Call {
	for _, src := range c {
		if calls := src.CallsIn(path); len(calls) > 0 {
			return calls
		}
	}
	return nil
}

// Callers merges every source's list, in path then line order across
// sources — a name is one name across roots, matched by name alone.
func (c concatEntries) Callers(name string) []entry.Call {
	var out []entry.Call
	for _, src := range c {
		out = append(out, src.Callers(name)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out
}

func (c concatEntries) Candidates(word string) iter.Seq[entry.Entry] {
	return func(yield func(entry.Entry) bool) {
		for _, src := range c {
			for e := range src.Candidates(word) {
				if !yield(e) {
					return
				}
			}
		}
	}
}

// Filter is a parsed --query value: attribute name -> the OR'd values
// accepted for it. Different attribute names are AND'd together.
type Filter map[string][]string

// Every valid attribute is filterable by construction ("attribute
// names appearing in output are exactly the names --query accepts") —
// there is deliberately no second, separately-maintained list of
// filterable names: a language module that adds a position attribute
// (module, receiver, type, or a future language's own) becomes
// filterable the moment it is valid, via matchesAny's default case,
// with nothing else to register (the split between
// ValidAttributes and a hand-maintained filterable set is what left
// this false).
//
// name was the one exception: this
// invariant was restored three times (for kind/scope, for the
// positions, for size/declarations/line) and each time left one
// name still unfilterable, most recently this one.
// Rather than repeating the pattern, name is filterable too
// now (matchesAny, below), as an exact match — deliberately distinct
// from find's own positional word, which still does a case-insensitive
// substring match against name (see tier). The two coexist because they
// answer different questions: the positional word is "what looks like
// this", --query 'name:...' is "exactly this, as one more AND'd
// condition alongside path, kind, project, ...". Browsing a place (no
// search word, only --query) can now also narrow to one
// declaration by its exact name, which it could not before.

// ValidAttributes returns the common attribute names plus every
// language-position name actually present in entries: "the set of valid
// attribute names is derived from index contents, not maintained
// separately". scope, lang, ext, size, declarations, line, callers and
// test joined the common set — every
// one of them a common Entry field, present (if often zero) on every
// entry, the same standing path/name/kind/project already have, not
// something derived per repository like a language position.
func ValidAttributes(src Entries) map[string]bool {
	valid := map[string]bool{
		"path": true, "name": true, "kind": true, "project": true,
		"scope": true, "lang": true, "ext": true,
		"size": true, "declarations": true, "line": true,
		"test":    true,
		"callers": true, "calls": true,
	}
	for e := range src.All() {
		for _, p := range e.Position {
			valid[p.Name] = true
		}
	}
	return valid
}

// Parse tokenizes a --query value into a Filter. The argument is one
// shell word; giraffe does its own tokenisation within it: attributes
// are whitespace-separated, each is name:value with no space after the
// colon, and a value containing whitespace is wrapped in single quotes.
func Parse(raw string, validAttributes map[string]bool) (Filter, error) {
	tokens, err := tokenize(raw)
	if err != nil {
		return nil, err
	}
	f := make(Filter)
	for _, tok := range tokens {
		i := strings.IndexByte(tok, ':')
		if i <= 0 || i == len(tok)-1 {
			return nil, fmt.Errorf("malformed attribute %q: expected name:value", tok)
		}
		name, value := tok[:i], tok[i+1:]
		if !validAttributes[name] {
			return nil, fmt.Errorf("unknown attribute %q; valid attributes for this repository: %s", name, strings.Join(sortedKeys(validAttributes), ", "))
		}
		f[name] = append(f[name], value)
	}
	return f, nil
}

func tokenize(s string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			inQuote = !inQuote
		case c == ' ' && !inQuote:
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if inQuote {
		return nil, fmt.Errorf("unterminated quote in query: %q", s)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Match reports whether e satisfies every attribute in f. path matches by
// substring (not a prefix; a value
// carrying "/" still behaves like a prefix in practice, since that is
// what a substring of a path with a directory separator in it is);
// project matches exactly, or by its last element alone
// (a nested project is named by its path, services/a/util, and
// project:util selects it and services/b/util both).
func (f Filter) Match(e entry.Entry) bool {
	for name, values := range f {
		if !matchesAny(name, e, values) {
			return false
		}
	}
	return true
}

func matchesAny(name string, e entry.Entry, values []string) bool {
	for _, v := range values {
		switch name {
		case "path":
			if strings.Contains(e.Path, v) {
				return true
			}
		case "project":
			if e.Project == v || path.Base(e.Project) == v {
				return true
			}
		case "kind":
			if e.Kind == v {
				return true
			}
		case "scope":
			if e.Scope == v {
				return true
			}
		case "lang":
			if e.Lang == v {
				return true
			}
		case "ext":
			if e.Ext == v {
				return true
			}
		case "name":
			// Exact match, deliberately distinct from
			// find's own positional word, which substring-matches Name
			// case-insensitively (see tier) — the two are different
			// questions, not two spellings of the same one.
			if e.Name == v {
				return true
			}
		case "size":
			if strconv.FormatInt(e.Size, 10) == v {
				return true
			}
		case "declarations":
			if strconv.Itoa(e.DeclCount) == v {
				return true
			}
		case "test":
			// A boolean fact printed only when true (entry.Entry.Test's
			// own doc) but filterable both ways — a caller who wants only
			// production code types test:false, not the absence of a
			// constraint.
			if strconv.FormatBool(e.Test) == v {
				return true
			}
		case "line":
			// The value a result line prints (entry.Entry.LineRange —
			// "19-62", or "19" for a one-liner) matches as pasted;
			// the bare start line matches too, so a caller who read
			// line:19-62 and typed line:19 is not told the declaration
			// is not there. A file entry has no line and matches neither.
			if e.Line > 0 && (e.LineRange() == v || strconv.Itoa(e.Line) == v) {
				return true
			}
		case "calls":
			// A callee as the calls: block prints it:
			// its name, or its place, by substring like callers: —
			// calls:Validate keeps every declaration whose body calls a
			// name containing Validate.
			for _, c := range e.Calls {
				if strings.Contains(c.Name, v) || strings.Contains(c.Path+":"+c.Line, v) {
					return true
				}
			}
		case "callers":
			// A site as the callers: line prints it (entry.Call.Place,
			// path:line), matched by substring the way path: is: the
			// whole site as pasted, or a file, which
			// keeps every declaration that file calls; that is the
			// call-site index's other direction asked from the query side.
			for _, c := range e.Callers {
				if strings.Contains(c.Place(), v) {
					return true
				}
			}
		default:
			// A language position (module, receiver, type, or a future
			// language module's own) — not a fixed case here, since
			// entry.Entry holds these as named pairs precisely so a
			// module adds one without changing this type. Any
			// name ValidAttributes reports as present is reachable
			// here by construction: it came from some entry's own
			// Position slice, so matching against Position is always
			// the right fallback, never a name this switch needs its
			// own case for.
			for _, p := range e.Position {
				if p.Name == name && p.Value == v {
					return true
				}
			}
		}
	}
	return false
}

// tier ranks how an entry matched word: 0 is an exact name match on a
// top-level declaration, 5 a path-only match, 6 no match at all. Lower
// is better.
//
// A method or field's name match is split into its own pair
// of tiers, below both of a top-level declaration's — not merely
// tie-broken within a shared tier (memberRank did that and
// it was not enough: it orders entries within a tier but cannot decide
// which fill the response budget once a tier holds more than
// maxResults entries on its own). This is evidential weight, not
// capacity: that a type is named the word says a great deal; that an
// unrelated type has a field named it says almost nothing, and
// the two must not compete for the same slots as equals. A member's
// exact match still outranks any doc or path match, top-level or not —
// it remains the strongest evidence available once no top-level name
// match exists, which is what keeps a query
// answered only by a method working exactly as before.
func tier(e entry.Entry, lowerWord string) int {
	if t, ok := nameTier(e, lowerWord); ok {
		return t
	}
	if t, ok := docPathTier(e, lowerWord); ok {
		return t
	}
	return noMatch
}

const noMatch = 6

// nameTier is tier's name-based half (tiers 0-3): an exact match on
// Name, or the word where a part of the name begins (ContainsWord),
// split by member-vs-top-level, with a
// member's exact match before a top-level substring. Factored out
// from tier so Search can run it only against the candidate set a
// posting list narrows to, rather than every entry — the
// check itself is unchanged, only when it runs.
func nameTier(e entry.Entry, lowerWord string) (int, bool) {
	member := isMember(e)
	switch {
	case strings.EqualFold(e.Name, lowerWord) && !member:
		return 0, true
	case strings.EqualFold(e.Name, lowerWord) && member:
		// A member named exactly the word before any name that merely
		// contains it.
		return 1, true
	case ContainsWord(e.Name, lowerWord) && !member:
		return 2, true
	case ContainsWord(e.Name, lowerWord) && member:
		return 3, true
	}
	return 0, false
}

// docPathTier is tier's remaining half (tiers 4-5): the word where a
// part of Doc or Path begins (ContainsWord), checked only for an entry nameTier already ruled out —
// tier's original switch never reaches these cases once a name match is
// found, and Search preserves that by construction (see Search).
func docPathTier(e entry.Entry, lowerWord string) (int, bool) {
	switch {
	case ContainsWord(DocOf(e), lowerWord):
		return 4, true
	case ContainsWord(e.Path, lowerWord):
		return 5, true
	}
	return 0, false
}

// DocOf is the documentation a search matches: the whole of it
// (entry.DocText), or Doc for an entry built without it.
func DocOf(e entry.Entry) string {
	if e.DocText != "" {
		return e.DocText
	}
	return e.Doc
}

// isMember reports whether e is a method or field rather than a
// top-level declaration or a file.
func isMember(e entry.Entry) bool {
	return e.Kind == "method" || e.Kind == "field"
}

// declFileRank orders a declaration above a file entry within the same
// match tier: a func or type named "retry" answering "does
// this exist" outranks the file retry.go merely being named that. This
// is a difference in how structured the entry is, not in which
// language it came from — lang is not read here, by design.
func declFileRank(e entry.Entry) int {
	if e.Kind == entry.KindFile {
		return 1
	}
	return 0
}

// scopeRank orders exported above unexported within the same match tier
// ("exported ranks above unexported by default"). Driven by
// Exported, not by comparing Scope's displayed value — the
// language module's boolean judgement, not a common-code guess at which
// of a language's own words means "exported".
func scopeRank(e entry.Entry) int {
	if e.Exported {
		return 0
	}
	return 1
}

// visible reports whether e may appear in search results. A
// declaration not referenceable outside its own project is hidden as
// noise the response budget cannot afford, but only for entries
// of another root (Foreign): a repository that holds several modules
// is one codebase to the person searching it, and an unexported function of a sibling
// module is exactly what a "where is it" question is after. Exported entries are
// always visible; a foreign root's unexported ones are not.
func visible(e entry.Entry) bool {
	return e.Exported || !e.Foreign
}

// Foreign presents another root's store as Entries whose every entry is
// marked Foreign, so visible hides what that root does
// not export. Callers pass through: a call site is a fact about a name.
//
// label is the name that root goes by in this invocation:
// its own project, rootProject, is shown as label, and each of its
// nested projects as label/<path>, so a project of another root never
// shares a name with one of the invocation's own (pkg here, other/pkg
// there). label == rootProject with no nested projects is the name the
// root had before.
func Foreign(src Entries, rootProject, label string) Entries {
	return foreignEntries{src, rootProject, label}
}

type foreignEntries struct {
	src                Entries
	rootProject, label string
}

func (f foreignEntries) All() iter.Seq[entry.Entry] {
	return f.mark(f.src.All())
}

func (f foreignEntries) Candidates(word string) iter.Seq[entry.Entry] {
	return f.mark(f.src.Candidates(word))
}

func (f foreignEntries) Callers(name string) []entry.Call {
	return f.src.Callers(name)
}

func (f foreignEntries) CallsIn(path string) []entry.Call {
	return f.src.CallsIn(path)
}

func (f foreignEntries) mark(seq iter.Seq[entry.Entry]) iter.Seq[entry.Entry] {
	return func(yield func(entry.Entry) bool) {
		for e := range seq {
			e.Foreign = true
			if e.Project == f.rootProject {
				e.Project = f.label
			} else if e.Project != "" {
				e.Project = f.label + "/" + e.Project
			}
			if !yield(e) {
				return
			}
		}
	}
}

// Search returns the entries matching word and every attribute in
// filter, ranked by tier first (exact top-level name match,
// then substring top-level name match, then exact member name match,
// then substring member name match, then doc first-line match, then
// path match — a member's name match now sits below both of a
// top-level declaration's, not merely tied and tie-broken against it,
// since it is weaker evidence of what the caller is looking for), then
// within a tier declaration-before-file-entry, then
// exported-before-unexported, then shorter-name-first, then name, then
// path. "Do not tune further" was
// written when the index held only top-level declarations; it is
// a calibration to recheck, not a permanent rule, now that
// members have changed the population it was calibrated against.
//
// Shorter name first, within a tier: a substring tier holds every name
// the word appears in, and the name the word covers more of is the
// closer match. Before this
// the tie-break was the name itself, alphabetically, so a page of
// eight showed whichever substring matches happened to sort first.
//
// package-scope entries outside it are excluded before ranking, not
// merely ranked low.
//
// src supplies two views rather than one materialized
// slice — All, and Candidates(word), narrowed by whatever posting list
// the source keeps (a name-trigram index, for the store this ships
// with). Name-based tiers (0-3) are found via Candidates; Doc/Path
// tiers (4-5) still visit every entry via All, since neither is
// posting-indexed (a scope decision, not an
// oversight) — but every entry visited there is decoded lazily from the
// store's mmap, not out of a slice already fully materialized in
// memory, so nothing not actually returned as a match is ever GC-owned.
func Search(src Entries, word string, filter Filter) []entry.Entry {
	lw := strings.ToLower(word)
	var ranked []rankedEntry
	// nameMatched records every entry nameTier already accounted for
	// (matched or not visible/filtered), keyed by identity, so the
	// second loop below — which checks Doc/Path — never re-examines an
	// entry the name-based pass already resolved. tier's original
	// switch never falls through to a Doc/Path check once a name match
	// is found; this preserves that without re-running nameTier over
	// every entry a second time (Candidates narrows the first
	// loop to a small set via the name-trigram posting list, so this
	// map stays small too — it is not the full-corpus structure it
	// would be if built from src.All()).
	nameMatched := make(map[string]bool)
	for e := range src.Candidates(word) {
		if !visible(e) {
			continue
		}
		t, ok := nameTier(e, lw)
		if !ok {
			continue
		}
		nameMatched[dedupKey(e)] = true
		if filter.constrainsCallers() {
			e = WithCallers(e, src)
		}
		if !filter.Match(e) {
			continue
		}
		ranked = append(ranked, rankedEntry{e: e, tier: t, declFile: declFileRank(e), scope: scopeRank(e)})
	}
	for e := range src.All() {
		if nameMatched[dedupKey(e)] {
			continue
		}
		if !visible(e) {
			continue
		}
		t, ok := docPathTier(e, lw)
		if !ok {
			continue
		}
		if filter.constrainsCallers() {
			e = WithCallers(e, src)
		}
		if !filter.Match(e) {
			continue
		}
		// tier, declFileRank and scopeRank are computed once
		// per matched entry here, not recomputed on every pairwise
		// comparison below. A word matching thousands of entries (a
		// common short name, now with members in the mix) drives
		// sort.SliceStable's comparator into the tens of thousands of
		// calls; tier() alone allocates via strings.ToLower on every
		// call, so recomputing it per comparison rather than per entry
		// turned an O(n) cost into an O(n log n) one for no reason.
		// The rank and the entry travel together in one slice so
		// sort.SliceStable's swaps cannot desynchronise them, which a
		// second, separately-swapped slice would risk.
		ranked = append(ranked, rankedEntry{e: e, tier: t, declFile: declFileRank(e), scope: scopeRank(e)})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		ri, rj := ranked[i], ranked[j]
		if ri.tier != rj.tier {
			return ri.tier < rj.tier
		}
		// Within a tier, a declaration from the code before one from a
		// test file: tests are indexed,
		// and a fake's method named exactly the word is a lesser answer
		// than the code's field named so.
		if ri.e.Test != rj.e.Test {
			return !ri.e.Test
		}
		if ri.declFile != rj.declFile {
			return ri.declFile < rj.declFile
		}
		if ri.scope != rj.scope {
			return ri.scope < rj.scope
		}
		if len(ri.e.Name) != len(rj.e.Name) {
			return len(ri.e.Name) < len(rj.e.Name)
		}
		if ri.e.Name != rj.e.Name {
			return ri.e.Name < rj.e.Name
		}
		// A name declared on several owners ties on everything above;
		// the declaration with the larger body comes before its path
		// decides: the short ones of a name are most
		// often the ones that forward to it, and the page's share for
		// the word may hold two.
		if si, sj := span(ri.e), span(rj.e); si != sj {
			return si > sj
		}
		return ri.e.Path < rj.e.Path
	})
	matches := make([]entry.Entry, len(ranked))
	for i, r := range ranked {
		matches[i] = r.e
	}
	return matches
}

// Ranked answers several words together: every entry
// that carries at least two of them, those carrying more of them
// first — what each word's own answer cannot show. Each word an entry carries adds its weight: how rare the word
// is in this index (ln(1 + entries/matches) — a word on 8 entries says
// more about the one that carries it than a word on 2,000 does) times
// how it matched there, by Search's own tiers (a name says more than a
// doc comment, a doc comment more than a path). Ties keep Search's
// order for the word that matched best. counts[i] is how many entries
// words[i] matched on its own, so a word that matched nothing is
// visible as 0 beside the ones that did.
//
// Nothing here knows a language: the words are matched as text, the
// same way Search matches one word, over whatever name, doc and path
// the language module (or none) gave an entry.
func Ranked(src Entries, words []string, filter Filter) (matches []entry.Entry, counts []int) {
	total := 0
	for range src.All() {
		total++
	}
	type scored struct {
		e        entry.Entry
		score    float64
		hits     int
		best     int // the best tier any word matched at
		declFile int
		scope    int
	}
	byKey := make(map[string]*scored)
	var order []*scored
	counts = make([]int, len(words))
	for i, w := range words {
		lw := strings.ToLower(w)
		found := Search(src, w, filter)
		counts[i] = len(found)
		if len(found) == 0 {
			continue
		}
		idf := math.Log(1 + float64(total)/float64(len(found)))
		for _, e := range found {
			t := tier(e, lw)
			k := dedupKey(e) + "\x00" + strconv.Itoa(e.Line)
			sc := byKey[k]
			if sc == nil {
				sc = &scored{e: e, best: noMatch, declFile: declFileRank(e), scope: scopeRank(e)}
				byKey[k] = sc
				order = append(order, sc)
			}
			sc.score += idf * tierWeight[t]
			sc.hits++
			sc.best = min(sc.best, t)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.hits != b.hits {
			return a.hits > b.hits
		}
		if a.best != b.best {
			return a.best < b.best
		}
		if a.declFile != b.declFile {
			return a.declFile < b.declFile
		}
		if a.scope != b.scope {
			return a.scope < b.scope
		}
		if len(a.e.Name) != len(b.e.Name) {
			return len(a.e.Name) < len(b.e.Name)
		}
		if a.e.Name != b.e.Name {
			return a.e.Name < b.e.Name
		}
		return a.e.Path < b.e.Path
	})
	for _, sc := range order {
		if sc.hits >= 2 {
			matches = append(matches, sc.e)
		}
	}
	return matches, counts
}

// tierWeight is how much a word says about an entry by where it
// matched there (Ranked), indexed by tier: an exact name, a name it is
// part of, a member's exact name, a member's name it is part of, the
// doc comment, the path.
var tierWeight = [...]float64{0: 3, 1: 2, 2: 2, 3: 1.5, 4: 1, 5: 0.5}

// rankedEntry pairs a matched entry with its ranking, computed once
// (see Search) rather than recomputed on every pairwise comparison
// during sorting.
type rankedEntry struct {
	e        entry.Entry
	tier     int
	declFile int
	scope    int
}

// dedupKey identifies an entry for Search's nameMatched set. Path+Name+
// Kind is unique in practice: two declarations at the same path with
// the same name and kind would already be a compile error in any
// extractable language, so no language module can produce two entries
// this key does not distinguish. entry.Entry itself is not comparable
// (Position is a slice), so a string key stands in for identity here.
func dedupKey(e entry.Entry) string {
	return e.Path + "\x00" + e.Name + "\x00" + e.Kind
}

// Browse returns every entry matching filter and visible (visible),
// ordered by path, then line, then name
// (browsing a place — find with no search word and a --query — lists
// what is there; there is no search word to rank matches against, so
// file order stands in for relevance order). Within one file the order
// is the file's own: a declaration's
// line is the order a reader of that file meets it in, and the file
// entry (line 0) comes first, ahead of everything declared inside it.
// Before this it was name order, which scattered a struct's fields
// alphabetically away from the struct and, once every line carried a
// range, printed line:117-134 above line:19-60 above line:32.
// filter must be non-empty; the caller (main.runFind) rejects an empty
// one, since browsing always names a place rather than dumping the
// whole index.
func Browse(src Entries, filter Filter) []entry.Entry {
	var out []entry.Entry
	for e := range src.All() {
		if !visible(e) {
			continue
		}
		if filter.constrainsCallers() {
			e = WithCallers(e, src)
		}
		if !filter.Match(e) {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// constrainsCallers reports whether f has a callers: constraint — the
// one attribute whose value is not on an entry as the store decodes it
// (see Entries.Callers), so Search and Browse attach it before matching
// only when the filter will look at it.
func (f Filter) constrainsCallers() bool {
	_, ok := f["callers"]
	_, ok2 := f["calls"]
	return ok || ok2
}

// span is how many lines a declaration covers: 1 for a one-line
// declaration, 0 for an entry with no line (a file).
func span(e entry.Entry) int {
	if e.Line == 0 {
		return 0
	}
	if e.EndLine < e.Line {
		return 1
	}
	return e.EndLine - e.Line + 1
}

// CodeFirst orders es with every result from a test file after every
// result that is not, each side keeping its own order:
// a test's name carries the words of what it tests and more, so it
// outranks the code it tests, and a reader looking for where something
// is wants the code first. Tests stay results; they come after.
func CodeFirst(es []entry.Entry) []entry.Entry {
	out := make([]entry.Entry, 0, len(es))
	for _, e := range es {
		if !e.Test {
			out = append(out, e)
		}
	}
	for _, e := range es {
		if e.Test {
			out = append(out, e)
		}
	}
	return out
}

// WithMembers attaches to each entry of targets its members: the
// entries in its own directory whose owning position (the second
// position pair, which a method or field carries after the file's
// shared one) has its name. One pass over
// src for every target of the call, ordered by path and line. A file
// entry, and an entry that is itself a member, has none.
//
// A file entry's members are its outline: the
// declarations in it that are not themselves members, in source order —
// what a reader handed a file opens it to see first.
func WithMembers(targets []*entry.Entry, src Entries) {
	want := make(map[string][]*entry.Entry)
	files := make(map[string][]*entry.Entry)
	for _, t := range targets {
		if t.Kind == entry.KindFile {
			files[t.Path] = append(files[t.Path], t)
			continue
		}
		if len(t.Position) > 1 {
			continue
		}
		k := path.Dir(t.Path) + "\x00" + t.Name
		want[k] = append(want[k], t)
	}
	if len(want) == 0 && len(files) == 0 {
		return
	}
	for e := range src.All() {
		if e.Kind == entry.KindFile || !visible(e) {
			continue
		}
		if len(e.Position) < 2 {
			for _, t := range files[e.Path] {
				t.Members = append(t.Members, e)
			}
			continue
		}
		for _, t := range want[path.Dir(e.Path)+"\x00"+e.Position[1].Value] {
			t.Members = append(t.Members, e)
		}
	}
	for _, ts := range files {
		want["\x00file\x00"+ts[0].Path] = ts
	}
	// A type's member called from outside the type's directory carries
	// those call sites: where the rest of the code uses
	// the type, which a reader handed it looked for next.
	for k, ts := range want {
		if strings.HasPrefix(k, "\x00file\x00") {
			continue
		}
		for _, t := range ts {
			dir := path.Dir(t.Path)
			for i, m := range t.Members {
				var outside []entry.Call
				for _, c := range WithCallers(m, src).Callers {
					if !c.Test && path.Dir(c.Path) != dir {
						outside = append(outside, c)
					}
				}
				t.Members[i].Callers = outside
			}
		}
	}
	for _, ts := range want {
		for _, t := range ts {
			sort.SliceStable(t.Members, func(i, j int) bool {
				if t.Members[i].Path != t.Members[j].Path {
					return t.Members[i].Path < t.Members[j].Path
				}
				return t.Members[i].Line < t.Members[j].Line
			})
		}
	}
}

// WithCallers returns e carrying where its name is called,
// ordered for a reader who will see a bounded prefix of the list
// (orderCallers). One key read; the caller decides which entries are
// worth it — a filter with a callers: constraint (Search, Browse), or
// the page and ## source entries about to be printed (main). A file
// entry is not called and carries none.
func WithCallers(e entry.Entry, src Entries) entry.Entry {
	if e.Kind == entry.KindFile {
		return e
	}
	sites := src.Callers(e.Name)
	if !holdsValue(e.Kind) {
		sites = callsOnly(sites)
	}
	e.Callers, e.CallersElsewhere = attributeCallers(e, sites, declared(src, e.Name))
	return e
}

// References is every site of e's name the index attributes to e
// (the language server's findReferences): its calls and
// its uses alike, ordered as WithCallers orders them. Name-based, as
// WithCallers is: a site is attributed by its qualifier and its
// directory, never by a resolved type.
func References(e entry.Entry, src Entries) []entry.Call {
	if e.Kind == entry.KindFile {
		return nil
	}
	own, _ := attributeCallers(e, src.Callers(e.Name), declared(src, e.Name))
	return own
}

// holdsValue reports whether a declaration of kind k names a value that
// a site refers to without calling it: a constant or a variable.
// Such a declaration's sites are its uses — where the
// value is checked, read or set — and a function's are its calls. A
// field's, a method's and a type's uses are not listed: a field is
// read in every method of its type, and listing those told a reader
// where the type lives, not what the name means,
// while a constant's uses are the places its value decides
// something, which is what a reader who found the constant looks for.
func holdsValue(kind string) bool {
	return kind == "const" || kind == "var"
}

// callsOnly is the sites among calls that are calls, in their order.
func callsOnly(calls []entry.Call) []entry.Call {
	var out []entry.Call
	for _, c := range calls {
		if !c.Use {
			out = append(out, c)
		}
	}
	return out
}

// WithCalls returns e carrying what its body calls
// (query.calleesOf): attached to the results a page prints, not by
// WithCallers, which members and used-from call for many entries.
func WithCalls(e entry.Entry, src Entries) entry.Entry {
	e.Calls, e.CallsMore = calleesOf(e, src)
	return e
}

// maxCallees is how many callees a page lists under calls:; the rest
// are a count (Entry.CallsMore), and no more than twice this many names
// are looked up for one entry, so a long body costs a page a bounded
// number of index reads.
const maxCallees = 5

// calleesOf resolves the names e's body calls to the declarations they
// reach. A call site says which declaration it lies in
// (Call.In: the function, or Type.Method), so the body's calls are the
// file's sites inside e, in line order, each distinct name once, e's
// own name skipped (a recursive call leads nowhere new). A name is
// placed the way attributeCallers attributes a site, read the other
// way (declarationOf): only when the call says it is that declaration's
// (reaches); otherwise the name is counted, not placed — a wrong place
// is worse than none.
func calleesOf(e entry.Entry, src Entries) ([]entry.Callee, int) {
	if e.Kind == entry.KindFile || e.Path == "" {
		return nil, 0
	}
	// A member's calls are attributed to Owner.Name (Call.In): the owner
	// is Go's receiver, or the pair after the file's shared one whatever
	// a language calls it — TypeScript's class.
	in := e.Name
	for i, p := range e.Position {
		if (p.Name == "receiver" || i == 1) && p.Value != "" {
			in = p.Value + "." + e.Name
		}
	}
	type called struct {
		name, via string
		self      bool
	}
	site := entry.Call{Path: e.Path, In: in}
	var names []called
	seen := map[string]bool{e.Name: true}
	for _, c := range src.CallsIn(e.Path) {
		if c.In != in || seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		names = append(names, called{c.Name, c.Via, c.Self})
	}
	var out []entry.Callee
	more := 0
	for i, n := range names {
		if len(out) == maxCallees || i == 2*maxCallees {
			more += len(names) - i
			break
		}
		site.Name, site.Via, site.Self = n.name, n.via, n.self
		d, ok := declarationOf(src, site)
		if !ok {
			more++
			continue
		}
		// A type, a constant, a variable or a field reached through call
		// syntax is a conversion or a value, not the next step of the
		// thread.
		if !callable(d) {
			continue
		}
		out = append(out, entry.Callee{Name: n.name, Path: d.Path, Line: d.LineRange()})
	}
	return out, more
}

// callable reports whether d is a declaration a body calls into: not a
// type, a constant, a variable or a field — in TypeScript's words also
// not a let, a property, an enum or its member, an interface, a
// namespace or a module, which a property use reached
// through call syntax resolves to as readily as Go's selector does.
func callable(d entry.Entry) bool {
	switch d.Kind {
	case "type", "const", "var", "field", entry.KindFile,
		"let", "property", "member", "enum", "interface", "namespace", "module":
		return false
	}
	return true
}

// declarationOf is the declaration the call site c reaches, and whether
// one could be told: the only declaration of c.Name that the site
// says is its (reaches). A site that more than one declaration or none
// reaches is not placed — a wrong place is worse than none.
func declarationOf(src Entries, c entry.Call) (entry.Entry, bool) {
	found := declared(src, c.Name)
	var hit []entry.Entry
	for _, d := range found {
		if reaches(d, c, found) {
			hit = append(hit, d)
		}
	}
	if len(hit) == 1 {
		return hit[0], true
	}
	return entry.Entry{}, false
}

// declared is every declaration of name in src (none for a name too
// short for a trigram, which is looked up by no walk of the index). Declarations are told apart by place, not
// dedupKey: three methods named alike in one file (an interface's
// implementations) are three places a call could reach, not one.
func declared(src Entries, name string) []entry.Entry {
	if len(name) < 3 {
		return nil
	}
	var found []entry.Entry
	seen := make(map[string]bool)
	for d := range src.Candidates(name) {
		key := dedupKey(d) + "\x00" + d.LineRange()
		if d.Kind == entry.KindFile || d.Name != name || seen[key] {
			continue
		}
		seen[key] = true
		found = append(found, d)
	}
	return found
}

// reaches reports whether the call site c is a call of d, d being one
// of found, every declaration of the name. A site is linked only when
// what it carries agrees with d; what cannot be told is not linked.
//
//   - A site that can not be d's by its kind is not (fits).
//   - A qualified site is d's when its qualifier names d (namesDeclaration),
//     whether d is the name's only declaration or not.
//   - A bare site goes first to what its own file declares and to
//     nothing else; else to the name's only declaration; else to the
//     only one declared in the site's own directory.
func reaches(d entry.Entry, c entry.Call, found []entry.Entry) bool {
	if !fits(d, c) || (d.Kind == "field" && !c.Use && fieldGivesWay(found)) {
		return false
	}
	if c.Via != "" {
		return namesDeclaration(d, c)
	}
	dir := path.Dir(c.Path)
	if len(found) == 0 {
		// A name too short to look up (declared): how many declare it
		// is not known, and a bare call is d's only beside it.
		return path.Dir(d.Path) == dir
	}
	var fit, local, beside int
	for _, p := range found {
		if !fits(p, c) {
			continue
		}
		fit++
		if p.Path == c.Path {
			local++
		}
		if path.Dir(p.Path) == dir {
			beside++
		}
	}
	switch {
	case local > 0:
		return d.Path == c.Path
	case fit == 1:
		return true
	}
	return beside == 1 && path.Dir(d.Path) == dir
}

// fieldGivesWay reports whether the name is also declared as something
// other than a field: a call of the name is then a call of that (or
// the conversion to a type of the name), and a field of the name takes
// no call.
func fieldGivesWay(found []entry.Entry) bool {
	for _, p := range found {
		if p.Kind != "field" {
			return true
		}
	}
	return false
}

// fits reports whether d is of a kind the site c can call: a bare call
// reaches no field or property and no method of a receiver (Go's
// function call does not reach a method, a method's call of a sibling
// is qualified), and `new T` reaches the class, not an object of the
// same name.
func fits(d entry.Entry, c entry.Call) bool {
	if c.Via == "" {
		if !c.Use && (d.Kind == "field" || d.Kind == "property") {
			return false
		}
		for _, p := range d.Position {
			if p.Name == "receiver" && p.Value != "" {
				return false
			}
		}
	}
	return d.Kind != "object" || !strings.Contains(c.Text, "new "+d.Name)
}

// ownerOf is the type the site's enclosing declaration (Call.In,
// Type.Name) belongs to, "" for a function or for no declaration.
func ownerOf(in string) string {
	i := strings.LastIndex(in, ".")
	if i < 0 {
		return ""
	}
	owner := in[:i]
	return owner[strings.LastIndex(owner, ".")+1:]
}

// namesDeclaration reports whether the qualifier of c names d: one of
// d's position values whole, d's directory (a package or module
// qualifier), or the site's own receiver (Call.Self) when the type the
// site lies in is d's. The last word of a type's name is no name for
// it here (namesValue reads it for ranking and for a map, where a
// wrong guess costs a place, not a link).
func namesDeclaration(d entry.Entry, c entry.Call) bool {
	if namesWhole(d, c.Via) {
		return true
	}
	if dir := path.Dir(d.Path); dir != "." && strings.EqualFold(c.Via, path.Base(dir)) {
		return true
	}
	owner := ownerOf(c.In)
	return c.Self && owner != "" && namesWhole(d, owner)
}

// namesWhole reports whether name is one of e's position values,
// compared case-insensitively.
func namesWhole(e entry.Entry, name string) bool {
	for _, p := range e.Position {
		if strings.EqualFold(name, p.Value) {
			return true
		}
	}
	return false
}

// attributeCallers picks, from every site of the name, the ones that are
// this declaration's own, ordered by orderCallers, and
// counts the rest. A site is this declaration's when it says so
// (reaches): the qualifier names it, or a bare call
// is the one its file or directory declares; a name declared once
// takes only the sites that agree with it, as a name declared more
// than once does. Every other site is a site of
// the name under some other declaration, and printing five of them
// said nothing about this one while filling the page's byte
// budget. found are the declarations of the name (declared). Matching is
// still by name and text, not
// by resolved type: an own site is a place to open, not a claim.
func attributeCallers(e entry.Entry, calls []entry.Call, found []entry.Entry) (own []entry.Call, elsewhere int) {
	if len(calls) == 0 {
		return nil, 0
	}
	for _, c := range calls {
		if reaches(e, c, found) {
			own = append(own, c)
		} else {
			elsewhere++
		}
	}
	return orderCallers(e, own), elsewhere
}

// Reaching is the files, other than e's own and other than tests, that
// hold a site of e beyond doubt: what a map ranks
// a declaration by. declarations is how many declarations share e's
// name, as the caller counted them over the index.
//
// A site names a name, and the index does not hold what lies outside
// the repository — a library's functions, a language's own — so a site
// goes to e only when it says it is e's:
//
//   - a member (a method, or a class's member) through a qualifier that
//     names its owner (namesPosition);
//   - a declaration at the top of its file through its directory's own
//     name, its package, or unqualified — in its
//     own directory, or anywhere when nothing else in the index has the
//     name (an import brings it in under its own name).
//
// This is attributeCallers made strict. A callers: line can afford a
// guess — its reader opens the site and sees — and a map cannot:
// err.Error() in a
// package that declares one Error method is not a call of it. What is
// not counted is undercounted, never another declaration's credit; a
// package named like one outside the index (a context package beside
// Go's own) is the one case a qualifier still cannot tell apart.
func Reaching(e entry.Entry, src Entries, declarations int) map[string]bool {
	out := map[string]bool{}
	if e.Kind == entry.KindFile {
		return out
	}
	sites := src.Callers(e.Name)
	if !holdsValue(e.Kind) {
		sites = callsOnly(sites)
	}
	dir := path.Dir(e.Path)
	member := false
	for i, p := range e.Position {
		if (p.Name == "receiver" || i == 1) && p.Value != "" {
			member = true
		}
	}
	for _, c := range sites {
		if c.Test || c.Path == e.Path || out[c.Path] {
			continue
		}
		var own bool
		switch {
		case member:
			own = namesPosition(e, c.Via)
		case c.Via == "":
			own = declarations <= 1 || path.Dir(c.Path) == dir
		default:
			own = dir != "." && strings.EqualFold(c.Via, path.Base(dir))
		}
		if own {
			out[c.Path] = true
		}
	}
	return out
}

// namesPosition reports whether via names one of e's position values
// (namesValue), the test orderCallers ranks by.
func namesPosition(e entry.Entry, via string) bool {
	for _, p := range e.Position {
		if namesValue(via, p.Value) {
			return true
		}
	}
	return false
}

// declarationsNamed counts the declarations in src named exactly name
// (case-insensitively, any kind but a file): one, and the name's call
// sites can only be its; more, and a site of the name is ambiguous
// among them (attributeCallers). Found through Candidates, the posting
// lists a name's trigrams narrow to; a name too short for a trigram
// would mean a walk of the whole index for each result on a page, so
// it is taken as shared rather than counted.
func declarationsNamed(src Entries, name string) int {
	if len(name) < 3 {
		return 2
	}
	seen := make(map[string]bool)
	for e := range src.Candidates(name) {
		if e.Kind == entry.KindFile || !strings.EqualFold(e.Name, name) {
			continue
		}
		seen[dedupKey(e)] = true
	}
	return len(seen)
}

// orderCallers ranks a name's call sites for the entry they are shown
// under: a site whose qualifier names one of the entry's own position
// values comes before one whose qualifier does not, and within each group the stored path-then-line order
// stands. "Names" is: the value equals the qualifier or ends with it,
// case-insensitively (namesValue) — a field or accessor is named for
// its type, in whole or by the type name's last word, and a one-letter
// receiver names nothing. Matching is by name; the qualifier is the one fact a
// call site carries about which one it means, and it puts the sites
// most likely to be this declaration's within the bounded prefix a
// result line prints, without resolving a type. Sites that match are
// no more certain than the rest — a place to open, as ## source is.
func orderCallers(e entry.Entry, calls []entry.Call) []entry.Call {
	if len(calls) == 0 {
		return nil
	}
	named := func(c entry.Call) bool { return namesPosition(e, c.Via) }
	out := make([]entry.Call, len(calls))
	copy(out, calls)
	// Named first; within each group a call from the code before one
	// from a test file (tests are indexed, and their
	// calls would otherwise fill the bounded prefix by
	// path order alone).
	sort.SliceStable(out, func(i, j int) bool {
		if ni, nj := named(out[i]), named(out[j]); ni != nj {
			return ni
		}
		return !out[i].Test && out[j].Test
	})
	return out
}

// namesValue reports whether a call's qualifier via names value: the
// whole of it, or its last word — a tail that starts at a capital —
// compared case-insensitively. A tail that starts mid-word
// is not a name for it, and an empty via (a bare call) names
// nothing.
func namesValue(via, value string) bool {
	if via == "" || len(via) > len(value) {
		return false
	}
	at := len(value) - len(via)
	if !strings.EqualFold(value[at:], via) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(value[at:])
	return at == 0 || unicode.IsUpper(r)
}

// DiagnoseFilter explains a zero-result answer that carried a non-empty
// filter: an unknown attribute *name* is
// already a parse-time error (Parse) — an unknown *value* was not,
// and read identically to a query whose constraints are all real but
// whose intersection happens to be empty. The index holds every value of
// every attribute, so which of those two happened is not a guess.
//
// Every attr:value pair in filter is checked against the whole index,
// independent of word and independent of the filter's other
// constraints — "is this a real value" is a fact about the corpus, not
// about this particular query, the same principle Suggest already
// applies to a missed word. A constraint whose value matches nothing
// anywhere, under any attribute, is reported as such; one whose value
// exists under a *different* attribute names every attribute it is real
// under, not the alphabetically-first one (a single
// first-match report hid an equally-true, more-useful answer.
// Listing the attributes a value actually appears under is not a guess
// and not a ranking — "no fuzzy matching, no spelling
// correction, no ranked candidates" governs invention, not enumeration
// of facts the index already holds). If every constraint turns out to be
// individually real, that is reported too, distinct from either — a
// query that legitimately intersected to nothing.
//
// Only meaningful once the caller already knows word+filter together
// matched nothing; DiagnoseFilter does not itself decide whether to
// call it, and returns nil for an empty filter (nothing to diagnose).
func DiagnoseFilter(src Entries, filter Filter) []string {
	if len(filter) == 0 {
		return nil
	}
	valid := ValidAttributes(src)
	attrs := make([]string, 0, len(filter))
	for attr := range filter {
		attrs = append(attrs, attr)
	}
	sort.Strings(attrs)

	var out []string
	for _, attr := range attrs {
		for _, v := range filter[attr] {
			if valueExists(src, attr, v) {
				continue
			}
			if others := findOtherAttrs(src, valid, attr, v); len(others) > 0 {
				out = append(out, fmt.Sprintf("%q is wrong - it is in [%s]", attr+":"+v, strings.Join(others, ", ")))
			} else {
				out = append(out, fmt.Sprintf("no such %s: %q", attr, v))
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "every constraint in this query matches something in the index on its own; their combination does not")
	}
	return out
}

// valueExists reports whether any entry in src satisfies attr:value —
// the same matchesAny a real filter would use, checked in isolation
// rather than as one AND'd condition among several, so the answer is
// about the corpus, not about the rest of the query it appeared in.
func valueExists(src Entries, attr, value string) bool {
	for e := range src.All() {
		if matchesAny(attr, e, []string{value}) {
			return true
		}
	}
	return false
}

// findOtherAttrs looks for value under every valid attribute except
// exclude, one pass over src rather than one pass per candidate
// attribute — each entry is checked against every not-yet-found
// attribute name before moving to the next entry. Unlike a first-match
// search, this cannot stop once one attribute is confirmed (a value
// can be genuinely real under more than one attribute, and reporting
// only the alphabetically-first one hid the more useful answer — see
// DiagnoseFilter); an already-found
// attribute is skipped on later entries so no attribute is confirmed
// twice, but every entry is still visited until every valid attribute
// is accounted for or the scan ends. Returns nil when value exists under
// no attribute at all, the same as exhausting every possibility rather
// than a guess. The returned slice is alphabetical, carrying no implied
// preference among the attributes found (an order by anything else
// — match count, an exactness heuristic — would be a ranking).
func findOtherAttrs(src Entries, valid map[string]bool, exclude, value string) []string {
	others := sortedKeys(valid)
	found := make(map[string]bool, len(others))
	remaining := len(others)
	if valid[exclude] {
		remaining--
	}
	for e := range src.All() {
		if remaining == 0 {
			break
		}
		for _, attr := range others {
			if attr == exclude || found[attr] {
				continue
			}
			if matchesAny(attr, e, []string{value}) {
				found[attr] = true
				remaining--
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	names := make([]string, 0, len(found))
	for attr := range found {
		names = append(names, attr)
	}
	sort.Strings(names)
	return names
}

// prefixLen picks how many leading characters of word two names must
// share to count as a near miss below: short enough to catch a small
// typo or an unfinished word, long enough that a one- or two-letter
// word does not match half the index.
func prefixLen(word string) int {
	n := len(word)
	if n > 4 {
		return 4
	}
	return n
}

// identifierTokens splits an identifier into its lowercase parts on
// camelCase, PascalCase, and snake_case/kebab-case boundaries.
// "runShow" -> ["run", "show"]; "showCommand" -> ["show",
// "command"]; "HTTPServer" -> ["http", "server"] (a run of uppercase
// letters breaks before the last one when it starts a new word, so an
// acronym does not swallow the word that follows it).
func identifierTokens(name string) []string {
	runes := []rune(name)
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, strings.ToLower(cur.String()))
			cur.Reset()
		}
	}
	for i, r := range runes {
		switch {
		case r == '_' || r == '-':
			flush()
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1])):
			flush() // lower/digit -> upper: "runShow" splits before "S"
			cur.WriteRune(r)
		case unicode.IsUpper(r) && i > 0 && i+1 < len(runes) && unicode.IsLower(runes[i+1]) && unicode.IsUpper(runes[i-1]):
			flush() // last of an uppercase run followed by lowercase: "HTTPServer" splits before "Server"
			cur.WriteRune(r)
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return tokens
}

// couldShareToken is a cheap necessary condition for sharesToken: a
// token equal to one of wordTokens must appear, verbatim, somewhere in
// name — a shared token is a substring by construction — so if none of
// wordTokens even appears as a case-insensitive substring of name,
// sharesToken is guaranteed false and the full boundary-aware split can
// be skipped entirely.
func couldShareToken(name string, wordTokens []string) bool {
	lower := strings.ToLower(name)
	for _, t := range wordTokens {
		if strings.Contains(lower, t) {
			return true
		}
	}
	return false
}

// sharesToken reports whether name has any identifier token in common
// with wordTokens (already split once by the caller, since Suggest
// checks it against every entry in the index).
func sharesToken(name string, wordTokens map[string]bool) bool {
	for _, t := range identifierTokens(name) {
		if wordTokens[t] {
			return true
		}
	}
	return false
}

// Suggest offers evidence-backed directions to try after word matched
// nothing (`## truncated` already tells a caller how to narrow the
// same question; nothing told it how to switch to a different one).
// Three things are cheap to check and are backed by the index rather
// than invented:
//
//   - a match exists but is hidden because it is another root's and not
//     exported there — the caller is looking from the wrong repository,
//     not at a name that does not exist
//   - a name elsewhere in the index shares word's leading characters —
//     worth trying if the word was a small typo
//   - a name elsewhere shares an identifier token with word once both
//     are split on camelCase/snake_case boundaries — worth
//     trying if the word guessed the wrong *shape* of a compound name
//     ("showCommand" for what was actually named "runShow": no shared
//     prefix, but both contain "show")
//
// The two near-name checks catch different misses and neither subsumes
// the other — a single-token typo ("Retri" for "Retry") shares a
// prefix but no whole token; a restructured compound name shares a
// token but often no prefix — so both run.
//
// Returns nil, not a fixed list of generic advice, when none holds: "do
// not fabricate a hint that is not backed by the index".
//
// couldShareToken gates the token-overlap check
// ("reduce what reaches the tokeniser with a cheap pre-filter").
// The pre-filter is a correct, cheap, universal filter rather
// than betting on how much a particular corpus's names repeat:
// sharesToken can only be true if some wordToken appears, verbatim, as
// a substring of name (a token is literally carved out of name), so
// checking that first is a true necessary condition — it never
// produces a false negative, only an occasional false positive
// (TestCouldShareToken_NecessaryButNotSufficient) that the real,
// boundary-aware check below still filters out correctly.
func Suggest(src Entries, word string) []string {
	lw := strings.ToLower(word)
	pl := prefixLen(lw)
	wordTokenList := identifierTokens(word)
	wordTokens := make(map[string]bool, len(wordTokenList))
	for _, t := range wordTokenList {
		wordTokens[t] = true
	}

	hiddenIn := make(map[string]int) // project -> count of matches hidden there
	nearPrefix := make(map[string]bool)
	nearToken := make(map[string]bool)
	// Suggest only runs once Search has already found nothing, so
	// every entry is visited here regardless — there is no candidate set
	// to narrow to when the answer is already "no name match anywhere."
	// The posting list speeds up confirming that (Search's own
	// Candidates lookup), not this pass, which is unaffected.
	for e := range src.All() {
		if tier(e, lw) != noMatch {
			if !visible(e) {
				hiddenIn[e.Project]++
			}
			continue
		}
		if pl >= 2 && len(e.Name) >= pl && strings.EqualFold(e.Name[:pl], lw[:pl]) {
			nearPrefix[e.Name] = true
			continue
		}
		if !couldShareToken(e.Name, wordTokenList) {
			continue
		}
		if sharesToken(e.Name, wordTokens) {
			nearToken[e.Name] = true
		}
	}

	var out []string
	if len(hiddenIn) > 0 {
		projects := make([]string, 0, len(hiddenIn))
		for p := range hiddenIn {
			projects = append(projects, p)
		}
		sort.Strings(projects)
		for _, p := range projects {
			out = append(out, fmt.Sprintf(
				"%d entries match %q in project %s but are not exported there — search again from within %s",
				hiddenIn[p], word, p, p))
		}
	}
	if len(nearPrefix) > 0 {
		out = append(out, "names in the index starting the same way: giraffe find "+joinCapped(nearPrefix, 5))
	}
	if len(nearToken) > 0 {
		out = append(out, "names in the index sharing part of the word: giraffe find "+joinCapped(nearToken, 5))
	}
	return out
}

// joinCapped sorts the keys of names and joins at most max of them,
// comma-separated — the response budget applies to a suggestion
// line the same as to a result line.
func joinCapped(names map[string]bool, max int) string {
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Strings(list)
	if len(list) > max {
		list = list[:max]
	}
	return strings.Join(list, " ")
}
