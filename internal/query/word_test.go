package query

import (
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// TestContainsWord: a word matches where a part of
// the text begins, case aside; a number is a whole number.
func TestContainsWord(t *testing.T) {
	tests := []struct {
		text, word string
		want       bool
	}{
		{"const maxShelfWalk = 50000", "50000", true},
		{"request is too long: 250000 bytes", "50000", false},
		{"500001 entries", "50000", false},
		{"maxWalk50000", "50000", true},
		{"page2", "2", true},
		{"StoreClient", "store", true},
		{"DiskStore", "store", true},
		{"DiskStorage", "store", false},
		{"ListFiles", "files", true},
		{"listFiles", "files", true},
		{"ListFiles", "istfiles", false},
		{"HTTPServer", "server", true},
		{"HTTPServer", "http", true},
		{"HTTPServer", "tps", false},
		{"LoadAwareMailbag", "email", false},
		{"LoadAwareMailbag", "mail", true},
		{"LoadAwareMailbag", "awaremailbag", true},
		{"pkg/archive/records.go", "archive", true},
		{"pkg/archive/records.go", "rchive", false},
		{"present_not_read", "not_read", true},
		{"manifest/never.md", "never.md", true},
		{"s.ListFiles(ctx)", "listfiles", true},
		{"コーパスの一覧", "一覧", true},
		{"v2Store", "store", true},
		{"", "a", false},
		{"abc", "", false},
	}
	for _, tt := range tests {
		if got := ContainsWord(tt.text, tt.word); got != tt.want {
			t.Errorf("ContainsWord(%q, %q) = %v, want %v", tt.text, tt.word, got, tt.want)
		}
	}
}

// TestIndexWord_SkipsAnInnerMatch: the offset is the first place the
// rule allows, past any place it does not.
func TestIndexWord_SkipsAnInnerMatch(t *testing.T) {
	text := "limit 250000 here; const walk = 50000"
	if got, want := IndexWord(text, "50000"), len("limit 250000 here; const walk = "); got != want {
		t.Fatalf("IndexWord = %d, want %d", got, want)
	}
}

// TestSearch_ANumberInsideALongerOneIsNoMatch: the
// doc comment that holds 250000 is not an answer for 50000, so find
// sends the word to the files' text.
func TestSearch_ANumberInsideALongerOneIsNoMatch(t *testing.T) {
	src := Slice([]entry.Entry{
		{Name: "payloadLimit", Kind: "var", Path: "net/upload.go", Line: 41, Doc: `matches "request is too long: 250000 bytes".`},
		{Name: "maxShelfWalk", Kind: "const", Path: "archive/records.go", Line: 532, Doc: "maxShelfWalk bounds the entries one answer lists."},
	})
	if got := Search(src, "50000", nil); len(got) != 0 {
		t.Fatalf("Search(50000) = %v, want none", got)
	}
	if got := Search(src, "250000", nil); len(got) != 1 || got[0].Name != "payloadLimit" {
		t.Fatalf("Search(250000) = %v, want payloadLimit", got)
	}
	if got := Search(src, "walk", nil); len(got) != 1 || got[0].Name != "maxShelfWalk" {
		t.Fatalf("Search(walk) = %v, want maxShelfWalk", got)
	}
}
