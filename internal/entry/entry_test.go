package entry

import "testing"

// A declaration's owner is Owner when the module sets it, else its second
// Position pair; a file and a top-level declaration have none.
func TestEntry_OwnerTypeAndMember(t *testing.T) {
	tests := []struct {
		name  string
		e     Entry
		owner string
	}{
		{"owner set", Entry{Name: "widget", Kind: "val", Owner: "Outer.Inner", Position: []Position{{Name: "package", Value: "p"}, {Name: "class", Value: "Inner"}}}, "Outer.Inner"},
		{"second pair", Entry{Name: "widget", Kind: "field", Position: []Position{{Name: "module", Value: "p"}, {Name: "type", Value: "Widget"}}}, "Widget"},
		{"one pair", Entry{Name: "Widget", Kind: "type", Position: []Position{{Name: "module", Value: "p"}}}, ""},
		{"no position", Entry{Name: "Widget", Kind: "class"}, ""},
		{"empty second pair", Entry{Name: "widget", Kind: "field", Position: []Position{{Name: "module", Value: "p"}, {Name: "type"}}}, ""},
		{"package owner", Entry{Name: "widget", Kind: "def", Owner: "widgets", OwnerIsPackage: true}, ""},
		{"file", FileEntry("p/w.scala", "proj", "scala"), ""},
	}
	for _, tt := range tests {
		if got := tt.e.OwnerType(); got != tt.owner {
			t.Errorf("%s: OwnerType = %q, want %q", tt.name, got, tt.owner)
		}
		if got := tt.e.Member(); got != (tt.owner != "") {
			t.Errorf("%s: Member = %v", tt.name, got)
		}
	}
}
