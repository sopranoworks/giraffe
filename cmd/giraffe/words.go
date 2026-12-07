package main

import (
	"sort"
	"strings"
	"unicode"
)

// findWords is the words find searches for, from its arguments:
// what a caller passes may be a sentence — "the
// bounded scan (50000) that matches a quoted title in pkg/archive, and
// the duplicate entry handling" — and a sentence's punctuation and
// function words are not what it is looking for. So:
//
//   - an argument with spaces is several words;
//   - each word loses the punctuation at its edges: (50000) is 50000,
//     pkg/archive, is pkg/archive; a word that is nothing but
//     punctuation is kept as it was;
//   - a word given twice is searched once;
//   - the common English function words (the, a, that, in, of, and …)
//     are dropped, when any other word remains;
//   - the words that look like identifiers — mixed case, a digit, or a
//     /, _ or . inside — come first, in the order given, then the rest:
//     the page answers word by word, and is full before the last word
//     when there are many.
//
// Nothing here knows a language's or a repository's words.
func findWords(args []string) []string {
	var words []string
	seen := map[string]bool{}
	for _, w := range splitWords(args) {
		if t := strings.TrimFunc(w, edgePunct); t != "" {
			w = t
		}
		if !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	var kept []string
	for _, w := range words {
		if !functionWords[strings.ToLower(w)] {
			kept = append(kept, w)
		}
	}
	if len(kept) > 0 {
		words = kept
	}
	sort.SliceStable(words, func(i, j int) bool { return identLike(words[i]) && !identLike(words[j]) })
	return words
}

// splitWords is the words of find's arguments: an argument with spaces
// in it is several words, so find 'a b c' searches a, b and c, as find
// a b c does. The grammar is unchanged — every argument after find is
// words — only one argument may hold several.
func splitWords(args []string) []string {
	var words []string
	for _, a := range args {
		words = append(words, strings.Fields(a)...)
	}
	return words
}

// edgePunct is what findWords strips from a word's edges: anything that
// is not a letter, a digit or an underscore.
func edgePunct(r rune) bool {
	return !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r))
}

// identLike reports whether a word looks like an identifier, a value or
// a path rather than an English word: an upper-case letter after its
// first letter, a digit, or a /, _ or . in it.
func identLike(w string) bool {
	for i, r := range w {
		if unicode.IsDigit(r) || r == '/' || r == '_' || r == '.' || (i > 0 && unicode.IsUpper(r)) {
			return true
		}
	}
	return false
}

// functionWords are the common English function words — articles,
// pronouns, prepositions, conjunctions, auxiliaries — that a sentence
// passed to find carries and no lookup is after.
var functionWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		a an the
		this that these those it its they them their there here
		i me my we us our you your he him his she her
		in on at of to for from with by into onto over under about against between through within without
		and or nor but so if then than as
		is are was were be been being am do does did done have has had
		can could will would shall should may might must
		not no
		what which who whom whose where when why how
		all any each every some such other own same
		also just only very too more most
		`) {
		m[w] = true
	}
	return m
}()
