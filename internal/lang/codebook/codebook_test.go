package codebook

import (
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// widgets is a made-up file with one declaration of every kind.
const widgets = `Package widgets.core

/// A widget in the pool.
Type Widget {
  /// The widget id.
  id: Int
  /**
   * The label.
   */
  label: VString
}

Dispatch Type Gadget(kind: Byte) {
  Case 1 => Type GadgetA {
    size: Int
  }
  Case 2 => Type GadgetB {
    size: Int
  }
}

Enum Color[Byte] {
  Red = 1,
  Green = 2,
}

Bits Flags[8] {
  ready: 1
  busy: 2
}

Constant Limit: Int = 3

Constant {
  /// The cap.
  Cap: Int = 4
}

Category Widgets[1]

StateSet {
  #idle = [open, closed]
}

External {
  Dispatch Type Outside
} => "x"

RequestHeader Head { id: Int } => Reply { status: Int }

InternalRequestHeader InnerHead { id: Int } => InnerReply { status: Int }

ResponseHeader Tail { status: Int }

/// Adds a widget.
Request WidgetPool[1](id: Int, label: VString) : Idle => WidgetReply(size: Int)

Protocol WidgetCount[2](id: Int) : * => WidgetCounted(total: Int)

Response WidgetReply[3](id: Int)

Notificaiton WidgetGone[4](id: Int)
`

func byName(es []entry.Entry) map[string]entry.Entry {
	m := map[string]entry.Entry{}
	for _, e := range es {
		m[e.Name+"/"+e.Owner] = e
	}
	return m
}

// Every declaration is listed with its kind, name, owner, line range
// and role; members have their type as owner.
func TestExtract_Declarations(t *testing.T) {
	es, calls, errs := extract("w/widgets.cb", "p", []byte(widgets))
	if errs != 0 || len(calls) != 0 {
		t.Fatalf("errors %d, calls %d, want none", errs, len(calls))
	}
	want := []struct {
		name, owner, kind, role string
		line, end               int
	}{
		{"Widget", "", "type", entry.RoleType, 3, 11},
		{"id", "Widget", "field", entry.RoleData, 5, 6},
		{"label", "Widget", "field", entry.RoleData, 7, 10},
		{"Gadget", "", "dispatch", entry.RoleType, 13, 20},
		{"GadgetA", "Gadget", "case", entry.RoleData, 14, 16},
		{"size", "Gadget.GadgetA", "field", entry.RoleData, 15, 15},
		{"GadgetB", "Gadget", "case", entry.RoleData, 17, 19},
		{"size", "Gadget.GadgetB", "field", entry.RoleData, 18, 18},
		{"Color", "", "enum", entry.RoleType, 22, 25},
		{"Red", "Color", "element", entry.RoleData, 23, 23},
		{"Green", "Color", "element", entry.RoleData, 24, 24},
		{"Flags", "", "bits", entry.RoleType, 27, 30},
		{"ready", "Flags", "element", entry.RoleData, 28, 28},
		{"busy", "Flags", "element", entry.RoleData, 29, 29},
		{"Limit", "", "constant", entry.RoleValue, 32, 32},
		{"Cap", "", "constant", entry.RoleValue, 35, 36},
		{"Widgets", "", "category", entry.RoleType, 39, 39},
		{"#idle", "", "stateset", entry.RoleType, 42, 42},
		{"Outside", "", "external", entry.RoleType, 46, 46},
		{"Head", "", "requestheader", entry.RoleType, 49, 49},
		{"id", "Head", "field", entry.RoleData, 49, 49},
		{"Reply", "", "responseheader", entry.RoleType, 49, 49},
		{"status", "Reply", "field", entry.RoleData, 49, 49},
		{"InnerHead", "", "internalrequestheader", entry.RoleType, 51, 51},
		{"id", "InnerHead", "field", entry.RoleData, 51, 51},
		{"InnerReply", "", "responseheader", entry.RoleType, 51, 51},
		{"status", "InnerReply", "field", entry.RoleData, 51, 51},
		{"Tail", "", "responseheader", entry.RoleType, 53, 53},
		{"status", "Tail", "field", entry.RoleData, 53, 53},
		{"WidgetPool", "", "request", entry.RoleType, 55, 56},
		{"id", "WidgetPool", "param", entry.RoleData, 56, 56},
		{"label", "WidgetPool", "param", entry.RoleData, 56, 56},
		{"size", "WidgetPool", "result", entry.RoleData, 56, 56},
		{"WidgetCount", "", "protocol", entry.RoleType, 58, 58},
		{"id", "WidgetCount", "param", entry.RoleData, 58, 58},
		{"total", "WidgetCount", "result", entry.RoleData, 58, 58},
		{"WidgetReply", "", "response", entry.RoleType, 60, 60},
		{"id", "WidgetReply", "param", entry.RoleData, 60, 60},
		{"WidgetGone", "", "notificaiton", entry.RoleType, 62, 62},
		{"id", "WidgetGone", "param", entry.RoleData, 62, 62},
	}
	got := byName(es)
	for _, w := range want {
		e, ok := got[w.name+"/"+w.owner]
		if !ok {
			t.Errorf("%s (owner %q) not listed", w.name, w.owner)
			continue
		}
		if e.Kind != w.kind || e.Role != w.role || e.Line != w.line || e.EndLine != w.end {
			t.Errorf("%s/%s: kind %q role %q lines %d-%d, want %q %q %d-%d",
				w.name, w.owner, e.Kind, e.Role, e.Line, e.EndLine, w.kind, w.role, w.line, w.end)
		}
		if e.Lang != "codebook" || e.Ext != "cb" || e.Project != "p" || e.Path != "w/widgets.cb" {
			t.Errorf("%s/%s: lang %q ext %q project %q path %q", w.name, w.owner, e.Lang, e.Ext, e.Project, e.Path)
		}
		if e.Member() != (w.owner != "") {
			t.Errorf("%s/%s: member %v", w.name, w.owner, e.Member())
		}
		if len(e.Position) == 0 || e.Position[0] != (entry.Position{Name: "package", Value: "widgets.core"}) {
			t.Errorf("%s/%s: position %v, want the package", w.name, w.owner, e.Position)
		}
	}
	// one file entry, and nothing but the declarations above
	files := 0
	for _, e := range es {
		if e.Kind == entry.KindFile {
			files++
			if e.Lang != "codebook" || e.Name != "widgets" {
				t.Errorf("file entry: lang %q name %q", e.Lang, e.Name)
			}
		}
	}
	if files != 1 || len(es) != len(want)+1 {
		t.Errorf("%d entries with %d file entries, want %d with 1", len(es), files, len(want)+1)
	}
}

// A request's signature is its whole declaration, its answer included,
// as a response's is.
func TestExtract_Signatures(t *testing.T) {
	es, _, _ := extract("w/widgets.cb", "p", []byte(widgets))
	got := byName(es)
	for name, want := range map[string]string{
		"WidgetPool/":  "Request WidgetPool[1](id: Int, label: VString) : Idle => WidgetReply(size: Int)",
		"WidgetCount/": "Protocol WidgetCount[2](id: Int) : * => WidgetCounted(total: Int)",
		"WidgetReply/": "Response WidgetReply[3](id: Int)",
		"WidgetGone/":  "Notificaiton WidgetGone[4](id: Int)",
	} {
		if g := got[name].Signature; g != want {
			t.Errorf("%s: signature %q, want %q", name, g, want)
		}
	}
}

// A one-line /// doc and a /** */ block both attach to the declaration
// that follows, wherever the parser put them.
func TestExtract_Docs(t *testing.T) {
	es, _, _ := extract("w/widgets.cb", "p", []byte(widgets))
	got := byName(es)
	for name, want := range map[string]string{
		"Widget/":      "A widget in the pool.",
		"id/Widget":    "The widget id.",
		"label/Widget": "The label.",
		"Cap/":         "The cap.",
		"WidgetPool/":  "Adds a widget.",
		"Color/":       "",
	} {
		e := got[name]
		if e.Doc != want || e.DocText != want {
			t.Errorf("%s: doc %q text %q, want %q", name, e.Doc, e.DocText, want)
		}
	}
}

// Consecutive /// lines are one doc, its first line the entry's Doc.
func TestExtract_DocLinesJoin(t *testing.T) {
	const src = "Package w\n\n/// First line.\n/// Second line.\nType Widget {\n  id: Int\n}\n"
	es, _, errs := extract("w.cb", "p", []byte(src))
	e := byName(es)["Widget/"]
	if errs != 0 || e.Doc != "First line." || e.DocText != "First line.\nSecond line." || e.Line != 3 {
		t.Errorf("errors %d doc %q text %q line %d", errs, e.Doc, e.DocText, e.Line)
	}
}

// A name in backquotes is listed without them.
func TestExtract_BackquotedName(t *testing.T) {
	const src = "Package w\n\nType `Type` {\n  `Request`: Int\n}\n"
	es, _, errs := extract("w.cb", "p", []byte(src))
	got := byName(es)
	if errs != 0 || got["Type/"].Kind != "type" || got["Request/Type"].Kind != "field" {
		t.Errorf("errors %d, entries %v", errs, names(es))
	}
	for _, e := range es {
		if strings.Contains(e.Name, "`") {
			t.Errorf("name %q keeps its backquotes", e.Name)
		}
	}
}

// A syntax error in the middle of a file costs only the declaration it
// is in: the ones before and after are listed, and the error is counted.
func TestExtract_SyntaxErrorInTheMiddle(t *testing.T) {
	const src = `Package w

Type Widget {
  id: Int
}

Type Broken {
  id Int ]
}

Type Gadget {
  size: Int
}
`
	es, _, errs := extract("w.cb", "p", []byte(src))
	got := byName(es)
	for _, k := range []string{"Widget/", "id/Widget", "Gadget/", "size/Gadget"} {
		if _, ok := got[k]; !ok {
			t.Errorf("%s not listed: %v", k, names(es))
		}
	}
	if errs < 1 {
		t.Errorf("errors %d, want the syntax error counted", errs)
	}
	for _, e := range es {
		if e.Kind == entry.KindFile && e.SyntaxErrors != errs {
			t.Errorf("file entry counts %d errors, extract %d", e.SyntaxErrors, errs)
		}
	}
	if _, _, clean := extract("w.cb", "p", []byte("Package w\n\nType Widget {\n  id: Int\n}\n")); clean != 0 {
		t.Errorf("a clean file counts %d errors", clean)
	}
}

// A file with nothing in it is still a file of the language.
func TestExtract_Empty(t *testing.T) {
	es, _, errs := extract("w.cb", "p", nil)
	if len(es) != 1 || es[0].Kind != entry.KindFile || es[0].Lang != "codebook" || errs != 0 {
		t.Errorf("entries %v errors %d", names(es), errs)
	}
}

func names(es []entry.Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Kind+" "+e.Owner+"."+e.Name)
	}
	return out
}
