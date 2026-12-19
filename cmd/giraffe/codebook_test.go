package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A repository holding .cb files: find lists their declarations, and dump
// reads them as parsed, with the syntax errors of one of them counted.
func TestCodebook_FindAndDump(t *testing.T) {
	dir := t.TempDir()
	for p, c := range map[string]string{
		"widgets/widgets.cb": "Package widgets.core\n\n/// A widget in the pool.\nType Widget {\n  id: Int\n}\n\n" +
			"Request WidgetPool[1](id: Int) : Idle => WidgetReply(size: Int)\n\nResponse WidgetReply[2](id: Int)\n",
		"widgets/broken.cb": "Package widgets.core\n\nType Gadget {\n  id: Int\n}\n\nType Spoiled {\n  id Int ]\n}\n\nType GadgetTwo {\n  id: Int\n}\n",
	} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644)
	}

	code, page := runIn(t, dir, "find", "Widget")
	if code != 0 {
		t.Fatalf("find: exit %d:\n%s", code, page)
	}
	for _, want := range []string{"name:Widget ", "name:WidgetPool ", "kind:type ", "kind:request ", "widgets/widgets.cb"} {
		if !strings.Contains(page, want) {
			t.Errorf("find Widget lacks %q:\n%s", want, page)
		}
	}
	code, page = runIn(t, dir, "find", "GadgetTwo")
	if code != 0 || !strings.Contains(page, "name:GadgetTwo ") {
		t.Errorf("find GadgetTwo (after the error in the file): exit %d:\n%s", code, page)
	}

	code, out, errOut := runIn2(t, dir, "dump")
	if code != 0 {
		t.Fatalf("dump: exit %d: %s %s", code, out, errOut)
	}
	f := strings.Split(strings.TrimSpace(errOut), "\t")
	if len(f) != 5 || f[2] != "not parsed: none" || f[4] != "syntax errors: 2 in 1 .cb" {
		t.Errorf("summary %q, want nothing unparsed and the errors of one .cb counted", f)
	}
	b, err := os.ReadFile(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	read, decls := map[string]string{}, map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		c := strings.Split(l, "\t")
		switch {
		case c[0] == "file":
			read[c[1]] = c[20]
		case c[0] == "decl" && c[4] == "codebook":
			decls[c[6]+"."+c[7]] = c[5]
		}
	}
	if read["widgets/widgets.cb"] != "parsed" || read["widgets/broken.cb"] != "parsed" {
		t.Errorf("read %v, want both parsed", read)
	}
	for k, kind := range map[string]string{".Widget": "type", "Widget.id": "field", ".WidgetPool": "request", "WidgetPool.id": "param",
		".WidgetReply": "response", ".Gadget": "type", ".GadgetTwo": "type"} {
		if decls[k] != kind {
			t.Errorf("decl %s is %q, want %q (all: %v)", k, decls[k], kind, decls)
		}
	}
}
