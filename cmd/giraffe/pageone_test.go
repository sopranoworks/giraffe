package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// widgetRepo writes a Scala repository in which the word is a file's
// name and six classes' names, each class with a val named the word,
// constructor parameters and methods, and objects in another directory
// calling every method of a class.
func widgetRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(p, body string) {
		t.Helper()
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Widget.cs", "// Widget\n")
	const classes = 6
	const methods = 18
	for c := 0; c < classes; c++ {
		var b strings.Builder
		fmt.Fprintf(&b, "package server\n\nclass Widget%c(", 'A'+c)
		for p := 0; p < 6; p++ {
			if p > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "p%d: Int", p)
		}
		b.WriteString(") {\n  private val widget: Int = 1\n")
		for m := 0; m < methods; m++ {
			fmt.Fprintf(&b, "  def operation%c%02d(x: Int): Int = x + widget\n", 'A'+c, m)
		}
		b.WriteString("}\n")
		write(fmt.Sprintf("server/Widget%c.scala", 'A'+c), b.String())
	}
	for o := 0; o < 24; o++ {
		c := o % classes
		var b strings.Builder
		fmt.Fprintf(&b, "package client\n\nobject Client%02d {\n  def run(): Unit = {\n", o)
		for m := 0; m < methods; m++ {
			fmt.Fprintf(&b, "    new server.Widget%c(1, 2, 3, 4, 5, 6).operation%c%02d(%d)\n", 'A'+c, 'A'+c, m, m)
		}
		b.WriteString("  }\n}\n")
		write(fmt.Sprintf("client/Client%02d.scala", o), b.String())
	}
	return dir
}

// A type used from elsewhere takes the page with the other results:
// page 1 of a word that names a file and six classes holds the file and
// several of the classes, not the file alone, and walking the pages
// prints every result once.
func TestFind_PageOneHoldsMoreThanOneEntry(t *testing.T) {
	dir := widgetRepo(t)
	code, page := runIn(t, dir, "find", "Widget")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, page)
	}
	var names, classes int
	for _, l := range resultLines(page) {
		names++
		if strings.Contains(l, " kind:class ") {
			classes++
		}
	}
	if testing.Verbose() {
		t.Logf("page 1:\n%s", page)
	}
	if names <= 2 || classes < 1 {
		t.Errorf("page 1 holds %d results, %d of them classes; want more than two and a class:\n%s", names, classes, page)
	}
	if len(page) > 10000 {
		t.Errorf("page 1 is %d bytes", len(page))
	}

	seen := map[string]int{}
	for p := 1; p <= 40; p++ {
		args := []string{"find", "Widget"}
		if p > 1 {
			args = []string{"--page", fmt.Sprint(p), "find", "Widget"}
		}
		_, out := runIn(t, dir, args...)
		lines := resultLines(out)
		for _, l := range lines {
			seen[l]++
		}
		if len(lines) == 0 {
			break
		}
	}
	for l, n := range seen {
		if n > 1 {
			t.Errorf("printed %d times: %s", n, l)
		}
	}
	if len(seen) < 7 {
		t.Errorf("the pages walked print %d results; want at least the file and the six classes", len(seen))
	}
}

// resultLines are the result lines of a page: the name: lines under
// ## results, not those of ## source or of a result's own blocks.
func resultLines(page string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(page, "\n") {
		switch {
		case strings.HasPrefix(l, "## "):
			in = l == "## results"
		case in && strings.HasPrefix(l, "name:"):
			out = append(out, l)
		}
	}
	return out
}
