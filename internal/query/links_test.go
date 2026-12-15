package query

import (
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

func member(name, kind, path, owner string) entry.Entry {
	e := entry.Entry{Name: name, Kind: kind, Path: path, Position: []entry.Position{
		{Name: "module", Value: path}, {Name: "receiver", Value: owner},
	}}
	if kind == "field" {
		e.Role = entry.RoleData
	}
	return e
}

// TestReaches: a site is linked to a declaration only when what the
// site carries agrees with it — its qualifier (Q), what its own file
// declares (L), the type it lies in (R), the declaration's kind (K) —
// and the right link beside a refused one is still made.
func TestReaches(t *testing.T) {
	top := func(name, path string) entry.Entry { return entry.Entry{Name: name, Kind: "func", Path: path} }
	tests := []struct {
		name  string
		found []entry.Entry
		site  entry.Call
		want  []bool // per declaration of found: does the site reach it
	}{
		// Q: a qualified site is linked only to what it names, also when the name is declared once.
		{"Q once, qualifier names another", []entry.Entry{top("Parse", "pkg/conf/conf.go")},
			entry.Call{Path: "cmd/run/run.go", Via: "strconv"}, []bool{false}},
		{"Q once, qualifier is the package", []entry.Entry{top("Parse", "pkg/conf/conf.go")},
			entry.Call{Path: "cmd/run/run.go", Via: "conf"}, []bool{true}},
		{"Q once, bare call elsewhere", []entry.Entry{top("Parse", "pkg/conf/conf.go")},
			entry.Call{Path: "cmd/run/run.go"}, []bool{true}},
		{"Q in the declaration's directory", []entry.Entry{top("Parse", "pkg/conf/conf.go"), top("Parse", "pkg/other/o.go")},
			entry.Call{Path: "pkg/conf/use.go", Via: "strconv"}, []bool{false, false}},
		{"Q owner names a member", []entry.Entry{member("Open", "method", "pkg/box/box.go", "Box"), member("Open", "method", "pkg/lid/lid.go", "Lid")},
			entry.Call{Path: "cmd/run/run.go", Via: "Box"}, []bool{true, false}},

		{"Q the last word of a type's name is no name for it", []entry.Entry{member("Post", "method", "p/paper.go", "PaperLedger")},
			entry.Call{Path: "p/use.go", Via: "ledger"}, []bool{false}},
		{"Q the whole name, in any case", []entry.Entry{member("Post", "method", "p/paper.go", "PaperLedger")},
			entry.Call{Path: "p/use.go", Via: "paperLedger"}, []bool{true}},

		// L: a bare call goes to what its own file declares and to no other.
		{"L own file", []entry.Entry{top("prime", "t/one.ts"), top("prime", "t/two.ts")},
			entry.Call{Path: "t/one.ts"}, []bool{true, false}},
		{"L two beside, none own", []entry.Entry{top("prime", "t/one.ts"), top("prime", "t/two.ts")},
			entry.Call{Path: "t/three.ts"}, []bool{false, false}},
		{"L only one beside", []entry.Entry{top("prime", "t/one.ts"), top("prime", "u/two.ts")},
			entry.Call{Path: "t/three.ts"}, []bool{true, false}},
		{"L none beside, several elsewhere", []entry.Entry{top("prime", "t/one.ts"), top("prime", "u/two.ts")},
			entry.Call{Path: "v/three.ts"}, []bool{false, false}},

		// R: a variable inside a method of the declaration's owner.
		{"R inside a method of the owner", []entry.Entry{member("Header", "field", "cmd/tail/tail.go", "TailOptions"), member("Header", "field", "client/c.go", "Client")},
			entry.Call{Path: "cmd/tail/tail.go", Via: "o", In: "TailOptions.Run", Use: true, Self: true}, []bool{true, false}},
		{"R another variable inside a method of the owner", []entry.Entry{member("Header", "field", "cmd/tail/tail.go", "TailOptions")},
			entry.Call{Path: "cmd/tail/tail.go", Via: "h", In: "TailOptions.Run", Use: true}, []bool{false}},
		{"R this inside a method of the owner", []entry.Entry{member("open", "method", "src/box.ts", "Box"), member("open", "method", "src/lid.ts", "Lid")},
			entry.Call{Path: "src/box.ts", Via: "this", In: "Box.close", Self: true}, []bool{true, false}},
		{"R inside a method of another type", []entry.Entry{member("Header", "field", "cmd/tail/tail.go", "TailOptions")},
			entry.Call{Path: "cmd/tail/tail.go", Via: "o", In: "Other.Run", Use: true, Self: true}, []bool{false}},
		{"R inside a function", []entry.Entry{member("Header", "field", "cmd/tail/tail.go", "TailOptions")},
			entry.Call{Path: "cmd/tail/tail.go", Via: "o", In: "Run", Use: true, Self: true}, []bool{false}},

		// K: the kind must fit.
		{"K bare call and a method", []entry.Entry{member("Hatch", "method", "p/c.go", "Nest"), top("Hatch", "p/s.go")},
			entry.Call{Path: "p/c.go"}, []bool{false, true}},
		{"K bare call and a property", []entry.Entry{{Name: "label", Kind: "property", Role: entry.RoleData, Path: "src/a.ts", Position: []entry.Position{{Name: "module", Value: "src/a.ts"}, {Name: "interface", Value: "Tag"}}}},
			entry.Call{Path: "src/b.ts"}, []bool{false}},
		{"K a field beside a method of its name", []entry.Entry{member("Relay", "field", "m/m.go", "Parcel"), member("Relay", "method", "m/m.go", "Depot")},
			entry.Call{Path: "m/m_test.go", Via: "Parcel"}, []bool{false, false}},
		{"K a lone field takes a qualified call", []entry.Entry{member("latch", "field", "m/m.go", "Parcel")},
			entry.Call{Path: "m/m_test.go", Via: "Parcel"}, []bool{true}},
		{"K new goes to the class", []entry.Entry{{Name: "Crate", Kind: "object", Role: entry.RoleSingleton, Path: "w/w.scala"}, {Name: "Crate", Kind: "class", Path: "w/w.scala"}},
			entry.Call{Path: "w/w.scala", Text: "Wrap(new Crate(x))"}, []bool{false, true}},
	}
	for _, tt := range tests {
		for i, d := range tt.found {
			if got := reaches(d, tt.site, tt.found); got != tt.want[i] {
				t.Errorf("%s: declaration %d (%s %s): reaches = %v, want %v", tt.name, i, d.Kind, d.Path, got, tt.want[i])
			}
		}
	}
}

// TestDeclarationOfQualifier: a callee called through a qualifier that
// names nothing of the declaration's is not placed, though it is the
// name's only declaration; one the qualifier names is.
func TestDeclarationOfQualifier(t *testing.T) {
	src := Slice([]entry.Entry{member("limits", "method", "app/box.go", "Box")})
	if d, ok := declarationOf(src, entry.Call{Name: "limits", Path: "app/run.go", Via: "rig"}); ok {
		t.Errorf("rig.limits placed at %s", d.Path)
	}
	if _, ok := declarationOf(src, entry.Call{Name: "limits", Path: "app/run.go", Via: "Box"}); !ok {
		t.Error("Box.limits not placed")
	}
}

// TestWithCallsSelf: a body's call through its own receiver is placed
// at the owner's method, though the name is declared on two types; a
// call through another variable of the same name-shape is not.
func TestWithCallsSelf(t *testing.T) {
	sites := []entry.Call{
		{Path: "src/box.ts", Name: "close", Line: 3, Via: "this", Self: true, In: "Box.run"},
		{Path: "src/box.ts", Name: "flush", Line: 4, Via: "b", In: "Box.run"},
	}
	src := Slice([]entry.Entry{
		{Name: "run", Kind: "method", Path: "src/box.ts", Line: 1, EndLine: 9, Position: []entry.Position{{Name: "module", Value: "src"}, {Name: "class", Value: "Box"}}, Callers: sites},
		{Name: "close", Kind: "method", Path: "src/box.ts", Line: 11, Position: []entry.Position{{Name: "module", Value: "src"}, {Name: "class", Value: "Box"}}},
		{Name: "close", Kind: "method", Path: "src/lid.ts", Line: 2, Position: []entry.Position{{Name: "module", Value: "src"}, {Name: "class", Value: "Lid"}}},
		{Name: "flush", Kind: "method", Path: "src/box.ts", Line: 15, Position: []entry.Position{{Name: "module", Value: "src"}, {Name: "class", Value: "Box"}}},
		{Name: "flush", Kind: "method", Path: "src/lid.ts", Line: 6, Position: []entry.Position{{Name: "module", Value: "src"}, {Name: "class", Value: "Lid"}}},
	})
	run := entry.Entry{Name: "run", Kind: "method", Path: "src/box.ts", Line: 1, EndLine: 9, Position: []entry.Position{{Name: "module", Value: "src"}, {Name: "class", Value: "Box"}}}
	got := WithCalls(run, src)
	if len(got.Calls) != 1 || got.Calls[0].Name != "close" || got.Calls[0].Path != "src/box.ts" || got.CallsMore != 1 {
		t.Errorf("calls %+v more %d, want close at Box and flush counted, not placed", got.Calls, got.CallsMore)
	}
}
