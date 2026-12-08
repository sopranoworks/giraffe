package query

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Where a word may match inside a longer token.
//
// A word matches a text — a name, a doc comment, a path, a file's text —
// where it begins a part of the text, case aside. A part begins:
//
//   - at the start of the text;
//   - after a character that is neither a letter nor a digit (a space, a
//     dot, a slash, an underscore, a hyphen);
//   - where a lowercase letter or a digit is followed by an uppercase one
//     (List|Files, v2|Store);
//   - at the last uppercase letter of a run that a lowercase one follows
//     (HTTP|Server);
//   - where a letter is followed by a digit or a digit by a letter
//     (page|2, 2|xl);
//   - anywhere among letters that have no case (Japanese, Chinese), which
//     carry no part boundary a text could show.
//
// So Store matches StoreClient and DiskStore, Files matches ListFiles,
// email does not match LoadAwareMailbag, and mail matches Mailbag: a
// word may be the start of a longer part, never its middle or its end.
//
// A number is a whole number: a word that begins with a digit only begins
// a match where a run of digits begins, and a word that ends with a digit
// only matches where the run of digits ends with it — 50000 matches
// "= 50000" and "maxWalk50000", never 250000 or 500001.
//
// Nothing here knows a language: the rule reads the characters of the
// text, the same for every file.

// ContainsWord reports whether text holds lowerWord (already lowercase)
// where a part of text begins, by the rule above.
func ContainsWord(text, lowerWord string) bool {
	return IndexWord(text, lowerWord) >= 0
}

// IndexWord is the byte offset in text of the first place lowerWord
// (already lowercase) matches by the rule above, or -1.
func IndexWord(text, lowerWord string) int {
	if lowerWord == "" {
		return -1
	}
	// Most texts do not hold the word at all; a plain search says so
	// before any rune is looked at.
	if !strings.Contains(strings.ToLower(text), lowerWord) {
		return -1
	}
	word := []rune(lowerWord)
	endsInDigit := unicode.IsDigit(word[len(word)-1])
	for off := 0; off < len(text); {
		r, size := utf8.DecodeRuneInString(text[off:])
		if unicode.ToLower(r) == word[0] && begins(text, off) {
			if end, ok := matchAt(text, off, word); ok {
				if !endsInDigit || end == len(text) || !unicode.IsDigit(firstRune(text[end:])) {
					return off
				}
			}
		}
		off += size
	}
	return -1
}

// matchAt reports whether word matches text at byte offset off, case
// aside, and where the match ends.
func matchAt(text string, off int, word []rune) (int, bool) {
	for _, w := range word {
		if off >= len(text) {
			return 0, false
		}
		r, size := utf8.DecodeRuneInString(text[off:])
		if unicode.ToLower(r) != w {
			return 0, false
		}
		off += size
	}
	return off, true
}

// begins reports whether a part of text begins at byte offset off.
func begins(text string, off int) bool {
	if off == 0 {
		return true
	}
	prev, _ := utf8.DecodeLastRuneInString(text[:off])
	cur, size := utf8.DecodeRuneInString(text[off:])
	if !alnum(prev) || !alnum(cur) {
		return true
	}
	if unicode.IsDigit(prev) != unicode.IsDigit(cur) {
		return true
	}
	if unicode.IsDigit(cur) {
		return false
	}
	if caseless(prev) || caseless(cur) {
		return true
	}
	if !unicode.IsUpper(prev) && unicode.IsUpper(cur) {
		return true
	}
	if unicode.IsUpper(prev) && unicode.IsUpper(cur) && off+size < len(text) {
		return unicode.IsLower(firstRune(text[off+size:]))
	}
	return false
}

func alnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// caseless is a letter of a script without case.
func caseless(r rune) bool {
	return unicode.IsLetter(r) && !unicode.IsUpper(r) && !unicode.IsLower(r) && !unicode.IsTitle(r)
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}
