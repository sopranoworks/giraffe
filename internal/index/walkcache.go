package index

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/sopranoworks/giraffe/internal/scanner"
)

// encodeWalkCache renders w as one self-contained line per (directory,
// mtime) fact and one per file or subdirectory name it held that time —
// the same self-contained-line shape encodeEnumCache already uses for
// what is structurally the same kind of fact: a cache blob this package
// persists in the same store, decoded the same defensive way. Every
// line names its own directory rather than relying on a "most recently
// declared directory" the way a nested format would, so decode order
// never matters (determinism is about output, not input order,
// but a decoder that depended on line order would be a second,
// needless source of nondeterminism to reason about).
func encodeWalkCache(w scanner.WalkCache) []byte {
	dirs := make([]string, 0, len(w.Dirs))
	for d := range w.Dirs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	var buf strings.Builder
	for _, d := range dirs {
		e := w.Dirs[d]
		fmt.Fprintf(&buf, "D\t%s\t%d\n", sanitize(d), e.ModTime)
		if e.Gitignore != "" {
			fmt.Fprintf(&buf, "G\t%s\t%s\n", sanitize(d), e.Gitignore)
		}
		files := append([]string(nil), e.Files...)
		sort.Strings(files)
		for _, f := range files {
			fmt.Fprintf(&buf, "F\t%s\t%s\n", sanitize(d), sanitize(f))
		}
		subdirs := append([]string(nil), e.Subdirs...)
		sort.Strings(subdirs)
		for _, sd := range subdirs {
			fmt.Fprintf(&buf, "S\t%s\t%s\n", sanitize(d), sanitize(sd))
		}
	}
	repos := make([]string, 0, len(w.Repos))
	for r := range w.Repos {
		repos = append(repos, r)
	}
	sort.Strings(repos)
	for _, r := range repos {
		a := w.Repos[r]
		fmt.Fprintf(&buf, "R\t%s\t%s\n", sanitize(r), a.Stamp)
		// Quoted: a name git ignores is matched byte for byte.
		for _, list := range []struct {
			tag   string
			paths []string
		}{{"W", a.Watched}, {"N", a.Nested}, {"I", a.Ignored}} {
			for _, p := range list.paths {
				fmt.Fprintf(&buf, "%s\t%s\t%s\n", list.tag, sanitize(r), strconv.Quote(p))
			}
		}
	}
	modules := make([]string, 0, len(w.Modules))
	for r := range w.Modules {
		modules = append(modules, r)
	}
	sort.Strings(modules)
	for _, r := range modules {
		a := w.Modules[r]
		fmt.Fprintf(&buf, "M\t%s\t%s\n", sanitize(r), a.Key)
		for _, p := range a.Paths {
			fmt.Fprintf(&buf, "P\t%s\t%s\n", sanitize(r), strconv.Quote(p))
		}
	}
	return []byte(buf.String())
}

// decodeWalkCache parses a walk-cache blob. Any shape it does not
// recognise is reported as ok=false, never an error — the caller's
// correct response is to walk cold, the same discard-and-rebuild
// convention the rest of the store follows.
func decodeWalkCache(blob []byte) (scanner.WalkCache, bool) {
	w := scanner.WalkCache{Dirs: make(map[string]scanner.WalkDirEntry), Repos: make(map[string]scanner.GitAnswer), Modules: make(map[string]scanner.Declared)}
	for _, line := range strings.Split(string(blob), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			return scanner.WalkCache{}, false
		}
		tag, dir, rest := fields[0], fields[1], fields[2]
		switch tag {
		case "R", "W", "N", "I":
			a := w.Repos[dir]
			if tag == "R" {
				a.Stamp = rest
			} else {
				p, err := strconv.Unquote(rest)
				if err != nil {
					return scanner.WalkCache{}, false
				}
				switch tag {
				case "W":
					a.Watched = append(a.Watched, p)
				case "N":
					a.Nested = append(a.Nested, p)
				case "I":
					a.Ignored = append(a.Ignored, p)
				}
			}
			w.Repos[dir] = a
			continue
		case "M", "P":
			a := w.Modules[dir]
			if tag == "M" {
				a.Key = rest
			} else {
				p, err := strconv.Unquote(rest)
				if err != nil {
					return scanner.WalkCache{}, false
				}
				a.Paths = append(a.Paths, p)
			}
			w.Modules[dir] = a
			continue
		}
		e := w.Dirs[dir]
		switch tag {
		case "G":
			e.Gitignore = rest
		case "D":
			mtime, err := strconv.ParseInt(rest, 10, 64)
			if err != nil {
				return scanner.WalkCache{}, false
			}
			e.ModTime = mtime
		case "F":
			e.Files = append(e.Files, rest)
		case "S":
			e.Subdirs = append(e.Subdirs, rest)
		default:
			return scanner.WalkCache{}, false
		}
		w.Dirs[dir] = e
	}
	return w, true
}
