package entry

import (
	"crypto/sha256"
	"encoding/hex"
)

// What an entry's Typed says.
const (
	// TypeWritten: the declaration states its type.
	TypeWritten = "written"
	// TypeUnwritten: the language lets the type be left out, it was, and
	// giraffe does not infer it.
	TypeUnwritten = "unwritten"
)

// BodyHash is Body's value for an initializer or body made of tokens:
// the first 12 hex digits of the SHA-256 of the tokens, each followed by
// a separator no token contains; "" for none. A language module passes
// the tokens as written, comments left out, so that only a change of
// tokens changes the hash.
func BodyHash(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	h := sha256.New()
	for _, t := range tokens {
		h.Write([]byte(t))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}
