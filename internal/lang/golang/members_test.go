package golang

import (
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// A method and a field record the type they belong to, a top-level
// declaration of each kind records none, and each kind has its role.
func TestExtract_MembersAndRoles(t *testing.T) {
	const src = `package w

type Widget struct{ size int }

func (w *Widget) Grow() {}

const Limit = 3

var widget = 1

func Make() {}
`
	es, _, handled, err := Extract(scanner.WithContent("w/w.go", []byte(src)), "p", nil)
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	want := map[string]struct {
		owner, role string
	}{
		"Widget": {"", entry.RoleType},
		"Grow":   {"Widget", entry.RoleCall},
		"size":   {"Widget", entry.RoleData},
		"Limit":  {"", entry.RoleValue},
		"widget": {"", entry.RoleValue},
		"Make":   {"", entry.RoleCall},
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
