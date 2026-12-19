package codebook

import (
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// pair is the value of the position pair called name, "" when the entry
// has none.
func pair(e entry.Entry, name string) string {
	for _, p := range e.Position {
		if p.Name == name {
			return p.Value
		}
	}
	return ""
}

// ofKind are the entries of kind under owner, in the order listed.
func ofKind(es []entry.Entry, kind, owner string) []entry.Entry {
	var out []entry.Entry
	for _, e := range es {
		if e.Kind == kind && e.Owner == owner {
			out = append(out, e)
		}
	}
	return out
}

// A message is named by the identifier before its [cmdid] or, with no
// cmdid, before its parenthesis; the one before that is a header, kept
// as a position pair on the message and on its members. Messages that
// share a header are listed under their own names.
func TestExtract_MessageNamedByItsOwnName(t *testing.T) {
	const src = `Package w.x

Request WidgetHead WidgetPool[1](id: Int) : Idle => WidgetReply(size: Int)

Request WidgetHead WidgetMove[2](to: Int) : Idle => WidgetReply(size: Int)

Request WidgetHead WidgetDrop[3](id: Int) : Idle => WidgetReply(size: Int)

Request WidgetBare[4](id: Int) : Idle => WidgetReply(size: Int)

Response WidgetHead WidgetAnswer[5](id: Int)

Notificaiton WidgetHead WidgetGone[6](id: Int)

Request WidgetNoId(id: Int) : Idle => WidgetReply(size: Int)

Response WidgetHead WidgetNoCmd(id: Int)
`
	es, _, errs := extract("w.cb", "p", []byte(src))
	if errs != 0 {
		t.Fatalf("%d syntax errors", errs)
	}
	for _, e := range es {
		if e.Name == "WidgetHead" {
			t.Errorf("the header is listed as a declaration: %s %s", e.Kind, e.Name)
		}
	}
	for _, c := range []struct{ kind, name, header, param string }{
		{"request", "WidgetPool", "WidgetHead", "id"},
		{"request", "WidgetMove", "WidgetHead", "to"},
		{"request", "WidgetDrop", "WidgetHead", "id"},
		{"request", "WidgetBare", "", "id"},
		{"response", "WidgetAnswer", "WidgetHead", "id"},
		{"notificaiton", "WidgetGone", "WidgetHead", "id"},
		{"request", "WidgetNoId", "", "id"},
		{"response", "WidgetNoCmd", "WidgetHead", "id"},
	} {
		got := ofKind(es, c.kind, "")
		var m *entry.Entry
		for i := range got {
			if got[i].Name == c.name {
				m = &got[i]
			}
		}
		if m == nil {
			t.Errorf("%s %s is not listed (%v)", c.kind, c.name, names(es))
			continue
		}
		if pair(*m, "header") != c.header {
			t.Errorf("%s: header %q, want %q", c.name, pair(*m, "header"), c.header)
		}
		ps := ofKind(es, "param", c.name)
		if len(ps) != 1 || ps[0].Name != c.param || pair(ps[0], "header") != c.header {
			t.Errorf("%s: params %v, want %s with header %q", c.name, names(ps), c.param, c.header)
		}
	}
}

// The answer is part of a request: its signature holds it, and its
// fields are members of kind result, in order, those of a second body
// marked answer=2.
func TestExtract_AnswerIsPartOfTheRequest(t *testing.T) {
	const one = "Package w\n\nRequest WidgetPool[1](id: Int) : Idle => WidgetReply(size: Int, label: VString) | WidgetFail(code: Int)\n"
	const two = "Package w\n\nRequest WidgetPool[1](id: Int) : Idle => WidgetReply(weight: Int, label: VString) | WidgetFail(code: Int)\n"
	a, _, errs := extract("w.cb", "p", []byte(one))
	b, _, _ := extract("w.cb", "p", []byte(two))
	if errs != 0 {
		t.Fatalf("%d syntax errors", errs)
	}
	ma, mb := byName(a)["WidgetPool/"], byName(b)["WidgetPool/"]
	if want := "Request WidgetPool[1](id: Int) : Idle => WidgetReply(size: Int, label: VString) | WidgetFail(code: Int)"; ma.Signature != want {
		t.Errorf("signature %q, want %q", ma.Signature, want)
	}
	if ma.Signature == mb.Signature {
		t.Errorf("an answer that changed leaves the signature %q", ma.Signature)
	}
	var got []string
	for _, e := range ofKind(a, "result", "WidgetPool") {
		got = append(got, e.Name+"="+pair(e, "answer"))
		if e.Role != entry.RoleData {
			t.Errorf("result %s has role %q", e.Name, e.Role)
		}
	}
	if want := "[size=1 label=1 code=2]"; len(got) != 3 || got[0] != "size=1" || got[1] != "label=1" || got[2] != "code=2" {
		t.Errorf("results %v, want %s", got, want)
	}
	rb := ofKind(b, "result", "WidgetPool")
	if len(rb) != 3 || rb[0].Name != "weight" {
		t.Errorf("results after the change %v", names(rb))
	}
	pa, pb := ofKind(a, "param", "WidgetPool"), ofKind(b, "param", "WidgetPool")
	if len(pa) != 1 || len(pb) != 1 || pa[0].Signature != pb[0].Signature || pa[0].Line != pb[0].Line {
		t.Errorf("params moved with the answer: %v / %v", names(pa), names(pb))
	}
	for _, e := range ofKind(a, "param", "WidgetPool") {
		if pair(e, "answer") != "" {
			t.Errorf("param %s has an answer pair", e.Name)
		}
	}
}

// A field's, a param's, a result's and an element's signature is its own
// text, with no separator: adding an element after another leaves the
// other's signature as it was.
func TestExtract_MemberSignatures(t *testing.T) {
	const before = "Package w\n\nEnum Color[Byte] {\n  Red = 1,\n}\n"
	const after = "Package w\n\nEnum Color[Byte] {\n  Red = 1,\n  Green = 2,\n}\n"
	a, _, _ := extract("w.cb", "p", []byte(before))
	b, _, _ := extract("w.cb", "p", []byte(after))
	if x, y := byName(a)["Red/Color"].Signature, byName(b)["Red/Color"].Signature; x != "Red = 1" || y != x {
		t.Errorf("Red: %q before, %q after, want %q twice", x, y, "Red = 1")
	}
	if g := byName(b)["Green/Color"].Signature; g != "Green = 2" {
		t.Errorf("Green: %q", g)
	}
	const src = "Package w\n\nType Widget {\n  id: Int\n}\n\nBits Flags[8] {\n  ready: 1\n  busy: 2\n}\n\nRequest WidgetPool[1](size: Int, label: VString) : Idle => WidgetReply(total: Int)\n"
	es, _, _ := extract("w.cb", "p", []byte(src))
	got := byName(es)
	for k, want := range map[string]string{
		"id/Widget":        "id: Int",
		"ready/Flags":      "ready: 1",
		"busy/Flags":       "busy: 2",
		"size/WidgetPool":  "size: Int",
		"label/WidgetPool": "label: VString",
		"total/WidgetPool": "total: Int",
	} {
		if got[k].Signature != want {
			t.Errorf("%s: signature %q, want %q", k, got[k].Signature, want)
		}
	}
}

// A field with no name of its own, written `: Type` or `*: Type`, is
// listed as an embed named by its type.
func TestExtract_EmbeddedType(t *testing.T) {
	const src = "Package w\n\nType Widget {\n  id: Int\n  : Gadget\n  *: Gizmo\n}\n"
	es, _, errs := extract("w.cb", "p", []byte(src))
	if errs != 0 {
		t.Fatalf("%d syntax errors", errs)
	}
	got := byName(es)
	for k, want := range map[string]struct{ kind, sig string }{
		"id/Widget":     {"field", "id: Int"},
		"Gadget/Widget": {"embed", ": Gadget"},
		"Gizmo/Widget":  {"embed", "*: Gizmo"},
	} {
		e, ok := got[k]
		if !ok || e.Kind != want.kind || e.Signature != want.sig || e.Role != entry.RoleData {
			t.Errorf("%s: %+v, want kind %q signature %q", k, e, want.kind, want.sig)
		}
	}
	if e := got["Gadget/Widget"]; e.Line != 5 || e.EndLine != 5 {
		t.Errorf("embed lines %d-%d, want 5-5", e.Line, e.EndLine)
	}
}
