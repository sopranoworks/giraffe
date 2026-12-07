package query

import (
	"iter"
	"path"
	"sort"

	"github.com/sopranoworks/giraffe/internal/entry"
)

// MethodSets is every Go method in an index grouped by its receiver's
// type and directory: what an interface's methods are
// matched against, by name alone.
type MethodSets struct {
	methods   map[methodOwner]map[string]bool
	types     map[methodOwner]entry.Entry
	firstPath map[methodOwner]string
}

type methodOwner struct{ dir, name string }

// GoMethodSets groups the methods among all by receiver, one pass.
func GoMethodSets(all iter.Seq[entry.Entry]) MethodSets {
	s := MethodSets{map[methodOwner]map[string]bool{}, map[methodOwner]entry.Entry{}, map[methodOwner]string{}}
	for e := range all {
		switch {
		case e.Kind == "method" && len(e.Position) > 1 && e.Position[1].Name == "receiver":
			o := methodOwner{path.Dir(e.Path), e.Position[1].Value}
			if s.methods[o] == nil {
				s.methods[o] = map[string]bool{}
				s.firstPath[o] = e.Path
			}
			s.methods[o][e.Name] = true
		case e.Kind == "type" && len(e.Position) < 2:
			s.types[methodOwner{path.Dir(e.Path), e.Name}] = e
		}
	}
	return s
}

// Implementing is the types whose methods include every one of methods,
// each as its type's entry when the index has one, else by name and the
// path of its first method; code before tests, then by path and name.
func (s MethodSets) Implementing(methods []string) []entry.Entry {
	var found []entry.Entry
	for o, ms := range s.methods {
		all := true
		for _, m := range methods {
			if !ms[m] {
				all = false
				break
			}
		}
		if !all {
			continue
		}
		if t, ok := s.types[o]; ok {
			found = append(found, t)
		} else {
			found = append(found, entry.Entry{Name: o.name, Path: s.firstPath[o]})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].Test != found[j].Test {
			return !found[i].Test
		}
		if found[i].Path != found[j].Path {
			return found[i].Path < found[j].Path
		}
		return found[i].Name < found[j].Name
	})
	return found
}
