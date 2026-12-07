package output

import (
	"fmt"
	"strings"
)

// RepoMap is what `giraffe map` prints: a short account
// of the repository a session starts in, put into an agent's context by
// a session-start hook rather than asked for. It is built from what the
// index already holds — the layout ## layout prints, the languages line,
// the projects, and the declarations the most other files call — and it
// reads as a map: no ## sections, no truncation hints.
type RepoMap struct {
	Name      string   // the repository's directory name
	Commit    string   // the commit line ## index prints
	Languages string   // the ## index languages line
	Projects  []string // "name N" for each project, when there is more than one
	Layout    []string // Summary.Layout's lines
	Decls     []MapDecl
}

// MapDecl is one declaration on the map, in the order it ranks.
type MapDecl struct {
	Path  string // repo-relative file path
	Line  int
	Kind  string
	Name  string
	Files int    // how many other files reach it, tests not counted
	Doc   string // the first line of its documentation
	// Members are a type's most called members, by name, most first.
	Members []string
}

// mapDocMax caps a declaration's doc on the map: one clause of what it
// is, not its documentation.
const mapDocMax = 72

// mapLayoutMax caps a layout line: the directory, its count and a
// clause of its doc.
const mapLayoutMax = 100

// mapFooter is the map's last line: how to find what the map leaves out.
const mapFooter = "More: giraffe find <words> looks up any name, doc comment or path in this index.\n"

// FormatMap renders m within budget bytes. The header, the languages,
// the projects and the layout come first, as long as they fit; then the
// declarations in rank order, each under its directory, while the next
// one still leaves room for the last line; then the last line. A
// declaration that does not fit ends the list, and nothing says the
// list was cut: the last line says where the rest is.
func FormatMap(m RepoMap, budget int) string {
	var b strings.Builder
	room := budget - len(mapFooter)
	add := func(s string) bool {
		if b.Len()+len(s) > room {
			return false
		}
		b.WriteString(s)
		return true
	}
	head := fmt.Sprintf("Repository map of %s, from giraffe's index (commit %s).\n", m.Name, m.Commit)
	if !add(head) {
		return ""
	}
	if m.Languages != "" {
		add("Declarations indexed: " + m.Languages + "\n")
	}
	if len(m.Projects) > 0 {
		add("Projects: " + strings.Join(m.Projects, ", ") + "\n")
	}
	if len(m.Layout) > 0 && add("\nTop-level directories, by declarations indexed, with the doc of their shallowest documented file:\n") {
		for _, l := range m.Layout {
			if !add("  " + clip(l, mapLayoutMax) + "\n") {
				break
			}
		}
	}

	// Choose the declarations that fit, in rank order: a directory's
	// heading is paid for by the first of its declarations shown.
	type group struct {
		dir   string
		lines []string
	}
	var groups []*group
	byDir := map[string]*group{}
	used := b.Len()
	intro := "\nMost used declarations, by how many other files call or use them — a type's members included (tests not counted):\n"
	used += len(intro)
	for _, d := range m.Decls {
		dir, file := splitDir(d.Path)
		line := fmt.Sprintf("  %s:%d %s %s (%d)", file, d.Line, d.Kind, d.Name, d.Files)
		if doc := strings.TrimSpace(d.Doc); doc != "" {
			line += " — " + clip(doc, mapDocMax)
		}
		if len(d.Members) > 0 {
			line += "; most called: " + strings.Join(d.Members, ", ")
		}
		line += "\n"
		cost := len(line)
		g := byDir[dir]
		if g == nil {
			cost += len(dir) + 1
		}
		if used+cost > room {
			break
		}
		used += cost
		if g == nil {
			g = &group{dir: dir}
			byDir[dir] = g
			groups = append(groups, g)
		}
		g.lines = append(g.lines, line)
	}
	if len(groups) > 0 {
		b.WriteString(intro)
		for _, g := range groups {
			b.WriteString(g.dir + "\n")
			for _, l := range g.lines {
				b.WriteString(l)
			}
		}
	}
	b.WriteString("\n")
	b.WriteString(mapFooter)
	return b.String()
}

// splitDir is a path's directory (with its trailing slash, "./" for the
// root) and its file name.
func splitDir(p string) (string, string) {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return "./", p
	}
	return p[:i+1], p[i+1:]
}

// clip shortens s to at most n bytes at a word boundary, marking the cut
// with "…" — a clause of the doc, never a broken rune.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndexByte(s[:n], ' ')
	if cut < n/2 {
		cut = n
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut--
		}
	}
	return strings.TrimRight(s[:cut], " ,;:") + "…"
}
