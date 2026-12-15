package scala

import (
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// A def, a val and a class parameter of a class record their owner, a
// top-level declaration of each kind records none, and each kind has its
// role.
func TestExtract_MembersAndRoles(t *testing.T) {
	const src = `package w

class Widget(val size: Int) {
  val widget = 1
  def grow(): Unit = ()
}

object WidgetRegistry

type Handle = Int

def make(): Int = 1

val limit = 3
`
	es, _ := extract("w/W.scala", "p", []byte(src))
	want := map[string]struct {
		owner, role string
	}{
		"Widget":         {"", entry.RoleCall},
		"size":           {"Widget", entry.RoleCall},
		"widget":         {"Widget", entry.RoleCall},
		"grow":           {"Widget", entry.RoleCall},
		"WidgetRegistry": {"", entry.RoleSingleton},
		"Handle":         {"", entry.RoleType},
		"make":           {"", entry.RoleCall},
		"limit":          {"", entry.RoleCall},
	}
	seen := 0
	for _, e := range es {
		w, ok := want[e.Name]
		if !ok || e.Kind == entry.KindFile {
			continue
		}
		seen++
		if e.OwnerType() != w.owner || e.Member() != (w.owner != "") || e.Role != w.role {
			t.Errorf("%s (%s): owner %q member %v role %q, want owner %q role %q", e.Name, e.Kind, e.OwnerType(), e.Member(), e.Role, w.owner, w.role)
		}
	}
	if seen != len(want) {
		t.Errorf("saw %d of %d declarations", seen, len(want))
	}
}

// A declaration in a package object is a top-level name of that
// package, not a member of a type; a method of a class inside it is a
// member of that class.
func TestExtract_PackageObjectIsNotAType(t *testing.T) {
	const src = `package w

package object widgets {
  def widget(): Int = 1
  val widgetLimit = 3
  class Gadget { def widget(): Int = 2 }
}

object WidgetRegistry {
  def widget(): Int = 3
}
`
	es, _ := extract("w/W.scala", "p", []byte(src))
	got := map[string]string{}
	for _, e := range es {
		if e.Kind == entry.KindFile {
			continue
		}
		got[e.Owner+"/"+e.Name+" "+e.Kind] = e.OwnerType()
	}
	want := map[string]string{
		"widgets/widget def":        "",
		"widgets/widgetLimit val":   "",
		"widgets/Gadget class":      "",
		"widgets.Gadget/widget def": "widgets.Gadget",
		"WidgetRegistry/widget def": "WidgetRegistry",
	}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			t.Errorf("%s: OwnerType %q (present %v), want %q; all %v", k, g, ok, w, got)
		}
	}
}
