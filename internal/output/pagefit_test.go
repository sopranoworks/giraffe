package output

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// widgetType is a type with members each used from other files, and
// callers and calls of its own: a result line far larger than the page.
func widgetType(name string, members, sites int) entry.Entry {
	e := entry.Entry{Name: name, Kind: "class", Path: "server/" + name + ".scala", Line: 3, EndLine: 40,
		LineText: "class " + name + "(p0: Int) {", Exported: true}
	for i := 0; i < members; i++ {
		m := entry.Entry{Name: fmt.Sprintf("operation%02d", i), Kind: "def", Line: 5 + i, EndLine: 5 + i}
		for j := 0; j < sites; j++ {
			m.Callers = append(m.Callers, entry.Call{Path: fmt.Sprintf("client/Client%02d.scala", j), Line: 5 + i})
		}
		e.Members = append(e.Members, m)
	}
	for j := 0; j < 5; j++ {
		e.Callers = append(e.Callers, entry.Call{Path: fmt.Sprintf("client/Client%02d.scala", j), Line: 5, In: "Client.run",
			Text: "new server." + name + "(1, 2, 3, 4, 5, 6).operation00(0)"})
		e.Calls = append(e.Calls, entry.Callee{Name: fmt.Sprintf("helper%02d", j), Path: "server/Helper.scala", Line: "3-9"})
	}
	e.CallersElsewhere = 30
	e.CallsMore = 4
	return e
}

func plain(name string) entry.Entry {
	return entry.Entry{Name: name, Kind: "def", Path: "server/" + name + ".scala", Line: 3, EndLine: 4, Exported: true}
}

// A type's members: line takes at most a page's share of the byte
// budget, members in source order, the rest a count; a file's outline:
// is not bounded that way.
func TestMembersLine_BoundedByAPageShare(t *testing.T) {
	e := widgetType("WidgetA", 18, 4)
	got := membersLine(e.Members, false, false)
	if len(got) > byteBudget/PageSize+1 {
		t.Errorf("members: line is %d bytes, want at most %d:\n%s", len(got), byteBudget/PageSize, got)
	}
	if !strings.HasPrefix(got, "  members: operation00 5 ← ") || !strings.Contains(got, " | +") || !strings.HasSuffix(got, " more\n") {
		t.Errorf("members come in source order and the rest are counted:\n%s", got)
	}
	short := membersLine(e.Members, false, true)
	if strings.Contains(short, "←") || !strings.HasPrefix(short, "  members: operation00 5 | operation01 6 | ") {
		t.Errorf("the short form names members without sites:\n%s", short)
	}
	if len(short) > byteBudget/PageSize+1 {
		t.Errorf("the short members: line is %d bytes", len(short))
	}

	outline := make([]entry.Entry, 40)
	for i := range outline {
		outline[i] = entry.Entry{Name: fmt.Sprintf("operation%02d", i), Line: i + 1, EndLine: i + 1}
	}
	if o := membersLine(outline, true, false); !strings.HasPrefix(o, "  outline: ") || !strings.Contains(o, "operation19 20") || !strings.HasSuffix(o, "| +20 more\n") {
		t.Errorf("a file's outline keeps its own bound of %d names:\n%s", maxMembers, o)
	}
}

// An entry whose line does not fit what is left of the page is printed
// short, and the page goes on.
func TestFit_ShortFormKeepsThePageGoing(t *testing.T) {
	big := widgetType("WidgetA", 18, 4)
	matches := []entry.Entry{plain("alpha"), big, plain("beta"), plain("gamma")}
	// What the page has left once alpha is on it: less than big's full
	// line and more than its short one.
	first := len(resultLine(matches[0], nil, false, false, nil))
	full := len(resultLine(big, nil, false, false, nil))
	short := len(resultLineIn(big, nil, false, false, nil, true))
	if short >= full {
		t.Fatalf("short form (%d) is not shorter than the full (%d)", short, full)
	}
	preamble := byteBudget - first - (full+short)/2
	shown, forms, rest := fitForms(matches, nil, false, false, nil, preamble, 1, 1)
	if len(shown) < 3 || shown[1].Name != "WidgetA" || !forms[1] || forms[0] {
		t.Fatalf("shown %d, forms %v: want alpha, WidgetA short, then the page going on", len(shown), forms)
	}
	if len(shown)+len(rest) != len(matches) {
		t.Errorf("shown %d and remainder %d are not all %d", len(shown), len(rest), len(matches))
	}
	if matches[1].Callers == nil || len(matches[1].Members) != 18 {
		t.Error("the caller's slice of matches was changed")
	}
	line := resultLineIn(shown[1], nil, false, false, nil, forms[1])
	if strings.Contains(line, "←") || strings.Contains(line, "in Client.run") ||
		!strings.Contains(line, "  callers: 5; 30 of the name elsewhere\n") || !strings.Contains(line, "  calls: 9\n") {
		t.Errorf("the short form has counts and no sites:\n%s", line)
	}
}

// An entry that fits in neither form ends the page and heads the next
// one, in full; walking the pages prints every entry once, in order.
func TestFit_NeitherFormEndsThePage(t *testing.T) {
	big := widgetType("WidgetA", 18, 4)
	matches := []entry.Entry{plain("alpha"), big, plain("beta"), plain("gamma")}
	first := len(resultLine(matches[0], nil, false, false, nil))
	short := len(resultLineIn(big, nil, false, false, nil, true))
	preamble := byteBudget - first - short + 1 // one byte short of fitting short
	shown, forms, rest := fitForms(matches, nil, false, false, nil, preamble, 1, 1)
	if len(shown) != 1 || shown[0].Name != "alpha" || len(rest) != 3 {
		t.Fatalf("page 1 holds %d entries (%v), want alpha alone", len(shown), forms)
	}
	shown2, forms2, _ := fitForms(matches, nil, false, false, nil, preamble, 2, 1)
	if len(shown2) == 0 || shown2[0].Name != "WidgetA" || forms2[0] {
		t.Fatalf("page 2 starts with %v in forms %v, want WidgetA in full", names(shown2), forms2)
	}

	var walked []string
	for p := 1; p < 10; p++ {
		s, _, _ := fitForms(matches, nil, false, false, nil, preamble, p, 1)
		if len(s) == 0 {
			break
		}
		walked = append(walked, names(s)...)
	}
	if strings.Join(walked, ",") != "alpha,WidgetA,beta,gamma" {
		t.Errorf("walking the pages printed %v", walked)
	}
}

func names(es []entry.Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}
