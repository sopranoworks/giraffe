package scala

import (
	"os"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

func sample(t *testing.T) ([]entry.Entry, []entry.Call) {
	t.Helper()
	b, err := os.ReadFile("testdata/sample.scala")
	if err != nil {
		t.Fatal(err)
	}
	return extract("a/Sample.scala", "p", b)
}

func find(es []entry.Entry, owner, name string) *entry.Entry {
	for i := range es {
		if es[i].Owner == owner && es[i].Name == name && es[i].Kind != entry.KindFile {
			return &es[i]
		}
	}
	return nil
}

// Kind, owner path, access as written, signature to
// the body without comments or annotations, parameter types, extent and
// doc, for each kind of declaration Scala has.
func TestExtract_Declarations(t *testing.T) {
	es, _ := sample(t)
	tests := []struct {
		owner, name, kind, access, sig, params string
		exported                               bool
	}{
		{"", "Foo", "case class", "public", `case class Foo[T <: Bar](val a: Int, private var b: String = "x", c: Long)(implicit ec: EC) extends Base(a) with Mixin[T]`, "", true},
		{"Foo", "a", "val", "public", "val a: Int", "", true},
		{"Foo", "b", "var", "private", `private var b: String = "x"`, "", false},
		{"Foo", "c", "val", "public", "c: Long", "", true}, // a case class's first list
		{"Foo", "m", "def", "protected[b]", "protected[b] def m(x: Int)(implicit y: Y): Future[Int]", "(Int)(Y)", false},
		{"Foo", "v1", "val", "public", "override lazy val v1, v2: Int", "", true},
		{"Foo", "v2", "val", "public", "override lazy val v1, v2: Int", "", true},
		{"Foo", "w", "var", "private[this]", "private[this] var w", "", false},
		{"Foo", "T2", "type", "public", "type T2 = Map[Int, String]", "", true},
		{"Foo", "abs", "def", "public", "def abs: Int", "", true},
		{"Foo", "p", "val", "public", "val (p, q)", "", true},
		{"Foo.Inner", "i", "def", "public", "def i", "", true},
		{"Foo", "given_Ordering_Int", "given", "public", "given Ordering[Int]", "", true},
		{"Color", "Red", "case", "public", "Red", "", true},
	}
	for _, tt := range tests {
		e := find(es, tt.owner, tt.name)
		if e == nil {
			t.Errorf("%s.%s: not extracted", tt.owner, tt.name)
			continue
		}
		if e.Kind != tt.kind || e.Scope != tt.access || e.Signature != tt.sig || e.Params != tt.params || e.Exported != tt.exported {
			t.Errorf("%s.%s: got kind %q access %q sig %q params %q exported %v", tt.owner, tt.name, e.Kind, e.Scope, e.Signature, e.Params, e.Exported)
		}
	}
	if e := find(es, "", "ec"); e != nil {
		t.Errorf("a case class's second list is not its fields: got %+v", e)
	}
	foo := find(es, "", "Foo")
	if foo.Line != 6 || foo.EndLine != 18 || foo.Doc != "Doc for Foo." || strings.Join(foo.Extends, ",") != "Base,Mixin[T]" {
		t.Errorf("Foo: lines %d-%d doc %q extends %v", foo.Line, foo.EndLine, foo.Doc, foo.Extends)
	}
	if got := foo.Position; len(got) != 1 || got[0] != (entry.Position{Name: "package", Value: "a.b.c"}) {
		t.Errorf("Foo: position %v, want package a.b.c (two package clauses)", got)
	}
}

// The signature is the same whatever the layout: whitespace, comments
// and annotations do not change it.
func TestSignature_LayoutFree(t *testing.T) {
	a := "class A {\n  def f(x:Int,y : String):Unit = ()\n}\n"
	b := "class A {\n  @nowarn(\"x\") /* c */ def f(\n    x: Int, // one\n    y: String\n  ): Unit = { () }\n}\n"
	ea, _ := extract("A.scala", "p", []byte(a))
	eb, _ := extract("A.scala", "p", []byte(b))
	fa, fb := find(ea, "A", "f"), find(eb, "A", "f")
	if fa.Signature != fb.Signature || fa.Signature != "def f(x: Int, y: String): Unit" || fa.Params != "(Int,String)" {
		t.Errorf("got %q and %q (%q)", fa.Signature, fb.Signature, fa.Params)
	}
}

// Calls, `new`, and selections that are not called (uses), each
// attributed to the declaration it is in.
func TestExtract_Calls(t *testing.T) {
	_, cs := sample(t)
	want := map[string]string{"g": "|false|Foo.m", "h": "z|false|Foo.m", "Q": "|false|Foo.m", "v": "k|true|Foo.m"}
	for _, c := range cs {
		w, ok := want[c.Name]
		if !ok {
			continue
		}
		got := c.Via + "|" + map[bool]string{true: "true", false: "false"}[c.Use] + "|" + c.In
		if got != w || c.Line != 11 {
			t.Errorf("%s: got %s at %d, want %s at 11", c.Name, got, c.Line, w)
		}
		delete(want, c.Name)
	}
	if len(want) > 0 {
		t.Errorf("missing sites: %v", want)
	}
}

func TestIsTestFile(t *testing.T) {
	for p, want := range map[string]bool{"m/src/test/scala/A.scala": true, "src/main/scala/A.scala": false, "x/FooSpec.scala": true, "src/multi-jvm/scala/B.scala": true} {
		if isTestFile(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}
