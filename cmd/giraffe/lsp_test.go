package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lspFixture is a repository the language server answers for: an
// interface, a type that declares both its methods, one that declares
// only one, and a caller.
func lspFixture(t *testing.T) (dir string, q *lspQuery) {
	t.Helper()
	dir = t.TempDir()
	files := map[string]string{
		"store.go": "package a\n\n// Store keeps values.\ntype Store interface {\n\tGet(k string) int\n\tPut(k string, v int)\n}\n",
		"mem.go": "package a\n\n// mem is a Store in memory.\ntype mem struct{ m map[string]int }\n\n" +
			"func (s *mem) Get(k string) int { return s.m[k] }\n\nfunc (s *mem) Put(k string, v int) { s.m[k] = v }\n",
		"half.go": "package a\n\ntype half struct{}\n\nfunc (half) Get(k string) int { return 0 }\n",
		"use.go":  "package a\n\nconst limit = 3\n\n// fill puts limit values.\nfunc fill(s *mem) {\n\ts.Put(\"a\", limit)\n\t_ = s.Get(\"a\")\n}\n\nfunc run() {\n\tfill(nil)\n}\n",
	}
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	st, code := buildSearchState(t.Context())
	if code != 0 {
		t.Fatalf("index: exit %d", code)
	}
	t.Cleanup(func() {
		for _, s := range st.stores {
			s.Close()
		}
	})
	return dir, &lspQuery{st: st, files: map[string][]string{}}
}

func at(t *testing.T, dir, file string, line, char int) json.RawMessage {
	t.Helper()
	b, _ := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uriOf(filepath.Join(dir, file))},
		"position":     map[string]any{"line": line - 1, "character": char - 1},
		"context":      map[string]any{"includeDeclaration": false},
	})
	return b
}

// places is each location as file:line (1-based), for comparing.
func places(t *testing.T, dir string, v any) []string {
	t.Helper()
	b, _ := json.Marshal(v)
	var ls []lspLocation
	if err := json.Unmarshal(b, &ls); err != nil {
		t.Fatalf("not locations: %s", b)
	}
	var out []string
	for _, l := range ls {
		p, _ := pathOf(l.URI)
		rel, _ := filepath.Rel(dir, p)
		out = append(out, rel+":"+itoa(l.Range.Start.Line+1))
	}
	return out
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestLSP_DefinitionReadsTheNameAtThePosition(t *testing.T) {
	dir, q := lspFixture(t)
	// use.go line 7: "\ts.Put(\"a\", limit)"; character 5 is the P of Put, 15 the l of limit.
	res, err := q.handle("textDocument/definition", at(t, dir, "use.go", 7, 5))
	if err != nil {
		t.Fatal(err)
	}
	if got := places(t, dir, res); strings.Join(got, " ") != "mem.go:8" {
		t.Errorf("definition of s.Put = %v, want mem.go:8", got)
	}
	res, _ = q.handle("textDocument/definition", at(t, dir, "use.go", 7, 15))
	if got := places(t, dir, res); strings.Join(got, " ") != "use.go:3" {
		t.Errorf("definition of limit = %v, want use.go:3", got)
	}
}

func TestLSP_ReferencesAreGiraffesCallSites(t *testing.T) {
	dir, q := lspFixture(t)
	res, err := q.handle("textDocument/references", at(t, dir, "use.go", 6, 6)) // fill
	if err != nil {
		t.Fatal(err)
	}
	if got := places(t, dir, res); strings.Join(got, " ") != "use.go:12" {
		t.Errorf("references of fill = %v, want use.go:12", got)
	}
}

func TestLSP_ImplementationsDeclareEveryMethod(t *testing.T) {
	dir, q := lspFixture(t)
	res, err := q.handle("textDocument/implementation", at(t, dir, "store.go", 4, 6)) // Store
	if err != nil {
		t.Fatal(err)
	}
	if got := places(t, dir, res); strings.Join(got, " ") != "mem.go:4" {
		t.Errorf("implementations of Store = %v, want mem.go:4 (half declares only Get)", got)
	}
	res, _ = q.handle("textDocument/implementation", at(t, dir, "store.go", 5, 2)) // Store.Get
	if got := places(t, dir, res); strings.Join(got, " ") != "mem.go:6" {
		t.Errorf("implementations of Store.Get = %v, want mem.go:6", got)
	}
}

func TestLSP_WorkspaceSymbolAndHover(t *testing.T) {
	dir, q := lspFixture(t)
	res, _ := q.handle("workspace/symbol", json.RawMessage(`{"query":"Store"}`))
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `"name":"Store","kind":11`) {
		t.Errorf("workspace/symbol Store has no interface Store: %s", b)
	}
	res, _ = q.handle("textDocument/hover", at(t, dir, "use.go", 6, 6))
	b, _ = json.Marshal(res)
	if !strings.Contains(string(b), "func fill(s *mem) {") || !strings.Contains(string(b), "fill puts limit values.") {
		t.Errorf("hover of fill lacks its line or its doc: %s", b)
	}
}

func TestLSP_CallHierarchy(t *testing.T) {
	dir, q := lspFixture(t)
	res, _ := q.handle("textDocument/prepareCallHierarchy", at(t, dir, "use.go", 6, 6))
	items, _ := res.([]callHierarchyItem)
	if len(items) != 1 {
		t.Fatalf("prepareCallHierarchy fill = %v", res)
	}
	p, _ := json.Marshal(map[string]any{"item": items[0]})
	in, _ := q.handle("callHierarchy/incomingCalls", p)
	b, _ := json.Marshal(in)
	if !strings.Contains(string(b), `"name":"run"`) {
		t.Errorf("incomingCalls of fill lacks run: %s", b)
	}
	out, _ := q.handle("callHierarchy/outgoingCalls", p)
	b, _ = json.Marshal(out)
	// s names neither Put nor either of the Gets (mem, half), and fill is
	// no method of theirs, so giraffe cannot tell which is called and
	// does not guess.
	if strings.Contains(string(b), `"name":"Put"`) || strings.Contains(string(b), `"name":"Get"`) {
		t.Errorf("outgoingCalls of fill: want neither Put nor Get: %s", b)
	}
}

func TestLSP_UnsupportedIsMethodNotFound(t *testing.T) {
	s := &lspServer{}
	_, err := s.dispatch(rpcMsg{Method: "textDocument/formatting"})
	if err == nil || err.Code != codeMethodNotFound {
		t.Errorf("formatting answered %v, want method not found", err)
	}
}

func TestLSP_ReadFrame(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("Content-Length: 2\r\nContent-Type: x\r\n\r\n{}"))
	b, err := readFrame(r)
	if err != nil || string(b) != "{}" {
		t.Errorf("readFrame = %q, %v", b, err)
	}
}

func TestLSP_Positions(t *testing.T) {
	line := "\tx := \"日本\" + name"
	off := strings.Index(line, "name")
	if c := character(line, off); byteOffset(line, c) != off {
		t.Errorf("character/byteOffset do not round-trip past non-ASCII: %d", c)
	}
}
