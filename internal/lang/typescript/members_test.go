package typescript

import (
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// A method, a property and an enum's member record the type they are
// declared in, a top-level declaration of each kind records none, and
// each kind has its role.
func TestExtract_MembersAndRoles(t *testing.T) {
	const src = `export class Widget {
  widget: number = 1;
  grow(): void {}
}
export interface Gadget { size: number }
export const limit = 3;
export let widgetCount = 0;
export function make(): void {}
export enum Shade { Dark }
export type Handle = number;
`
	_, es, _ := decls(t, "w/w.ts", src)
	want := map[string]struct {
		owner, role string
	}{
		"Widget":      {"", entry.RoleCall},
		"widget":      {"Widget", entry.RoleData},
		"grow":        {"Widget", entry.RoleCall},
		"Gadget":      {"", entry.RoleType},
		"size":        {"Gadget", entry.RoleData},
		"limit":       {"", entry.RoleValue},
		"widgetCount": {"", entry.RoleValue},
		"make":        {"", entry.RoleCall},
		"Shade":       {"", entry.RoleType},
		"Dark":        {"Shade", entry.RoleData},
		"Handle":      {"", entry.RoleType},
	}
	seen := 0
	for _, e := range es {
		w, ok := want[e.Name]
		if !ok {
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

// A declaration in a namespace or a module is one of that package's
// top-level names: the module still records where it is written, but
// not as a type's member. A method of a class inside the namespace is a
// member of that class.
func TestExtract_NamespaceIsNotAType(t *testing.T) {
	const src = `export namespace Widgets {
  export function widget(): void {}
  export const widgetLimit = 3;
  export class Gadget { widget(): void {} }
}
declare module "widgets" {
  export function widget(): void;
}
`
	_, es, _ := decls(t, "w/w.ts", src)
	got := map[string]string{}
	for _, e := range es {
		if e.Kind == entry.KindFile {
			continue
		}
		got[e.Name+" "+e.Kind] = e.OwnerType()
		if e.Name == "widget" || e.Name == "widgetLimit" || e.Name == "Gadget" {
			if e.OwnerPath() == "" {
				t.Errorf("%s %s: the module no longer records where it is written", e.Name, e.Kind)
			}
		}
	}
	want := map[string]string{
		"widget function":   "",
		"widgetLimit const": "",
		"Gadget class":      "",
		"widget method":     "Gadget",
	}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			t.Errorf("%s: OwnerType %q (present %v), want %q", k, g, ok, w)
		}
	}
}
