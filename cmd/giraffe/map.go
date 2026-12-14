package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/sopranoworks/giraffe/internal/crash"
	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/gconfig"
	"github.com/sopranoworks/giraffe/internal/index"
	"github.com/sopranoworks/giraffe/internal/output"
	"github.com/sopranoworks/giraffe/internal/query"
)

// `giraffe map` prints a short map of the repository the current
// directory is in: what it is made of, and the
// declarations the most other files call, cut to a fixed budget, ending
// with the one line on how to find more. It is named for what it
// prints — Aider's word for the same thing, a repository map — and it
// is a subcommand beside prepare because, like prepare, it is run for an
// agent rather than typed by one: `giraffe install` adds it to the
// agent's session-start hook, so the map reaches the agent's context at
// the start of a session and again after a compaction, without the
// agent choosing to ask for it.
//
// Run as a hook, it must never hold up or fail a session. Whatever goes
// wrong — no repository, an index that cannot be opened, a build that
// is not done within mapBound, a panic — it prints nothing, exits 0,
// and records what happened in the usage log. Its errors never reach
// standard error (mapMode, in main). A build cut off by the bound is
// finished by a detached prepare (continueBuild), so the next session
// has its map.

// mapBound is how long the map may take, index build included. A
// session-start hook delays the agent's first answer by however long it
// runs, so this is the most a session pays for the map: a few seconds.
// A repository whose first build is
// not done in time gets nothing from that session, the build goes on in
// a detached prepare, and the next session gets its map.
var mapBound = 5 * time.Second

// mapMode is set when the subcommand is map: errors are silent and every
// exit is 0.
var mapMode bool

// runMap prints the map, or nothing, and returns 0 either way.
func runMap(ctx context.Context) int {
	budget := gconfig.Load(gconfig.Dir()).MapBytes
	type result struct{ text string }
	ch := make(chan result, 1)
	go func() {
		defer crash.Handle()
		ch <- result{buildMapFn(ctx, budget)}
	}()
	select {
	case r := <-ch:
		fmt.Fprint(stdout, r.text)
	case <-time.After(mapBound):
		msg := fmt.Sprintf("giraffe map: no map within %s; printed nothing", mapBound)
		if err := continueFn(); err != nil {
			msg += "; the index build could not be handed on: " + err.Error()
		} else {
			msg += "; a detached giraffe prepare finishes the index build"
		}
		ulog.Fail("timeout", msg)
	}
	return 0
}

// continueFn is continueBuild; a test replaces it.
var continueFn = continueBuild

// continueBuild hands the index build on to a `giraffe prepare` of its
// own, detached from the session, when the map ran out of time: the
// usual reason is a first build of a large repository, and an agent may
// never run giraffe itself, so without this the build would be
// cut at the bound in every session and no session would get a map.
// The map still exits at once — this process ends, releasing the store
// and the writer lock, and the prepare (which waits for that lock)
// builds the index in its own process group, its output going nowhere,
// under its own ceilings. The next session's map finds the index.
func continueBuild() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "prepare")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// buildMapFn is buildMap; a test replaces it.
var buildMapFn = buildMap

// buildMap is the map's text, "" when there is none to print; why there
// is none is already in the usage log (fail, from buildSearchState) or
// is recorded here. Outside a git repository it does not index at all:
// a hook installed globally runs wherever a session starts, the home
// directory included, and the map is of a repository.
func buildMap(ctx context.Context, budget int) string {
	if repoDir() == "" {
		ulog.Fail("index", "giraffe map: not inside a git repository; indexed nothing, printed nothing")
		return ""
	}
	st, code := buildSearchState(ctx)
	defer func() {
		for _, s := range st.stores {
			_ = s.Close()
		}
	}()
	if code != 0 || len(st.roots) == 0 {
		return ""
	}
	// The map is of the repository the session is in: the home root,
	// which buildSearchState puts first.
	home := st.roots[0]
	src := home.src
	sum := output.Summarize(src.All(), st.commitLine, st.dispatched, nil, nil, nil)
	if sum.Symbols == 0 {
		ulog.Fail("index", "giraffe map: the index holds nothing; printed nothing")
		return ""
	}
	m := output.RepoMap{
		Name:      filepath.Base(home.dir),
		Commit:    st.commitLine,
		Languages: sum.Languages,
		Layout:    sum.Layout,
	}
	m.Decls, m.Projects = rankForMap(src, st.stores[0].Reaches(), budget)
	return output.FormatMap(m, budget)
}

// rankForMap orders the declarations worth knowing first, from the
// index's own structure and nothing else: a declaration ranks by how
// many other files reach it, tests not counted — the files that would
// break, or change, with it. A function's reach is the files that call
// it; a constant's or a variable's, the files that use it; a type's,
// the files that call any of its members, or the type itself — Go's methods, a class's members — since that is how code
// reaches a type that call sites can see. A member is on the map under
// its type, by name, its own callers counted the same way; a field, a
// property or an enum member is not on it, since only calls and the
// uses of constants and variables are indexed. Files and test
// declarations are not on it either.
//
// Counting is in two steps, because a call site names a name, not a
// declaration. First every declaration gets its name's share: the files
// calling the name (Store.Reaches, one pass over the call-site index)
// divided among the declarations of that name, a member's share going
// to its type. That orders the whole index cheaply. Then the leading
// few times as many as the budget can show are counted exactly, a site
// of a shared name going to a declaration only when its qualifier says
// so (query.Reaching). Ties go to the longer declaration, then path,
// line and name, so the same index prints the same map. It also returns
// the projects, when there is more than one, each with how many entries
// it holds.
func rankForMap(src query.Entries, reach map[string]index.Reach, budget int) ([]output.MapDecl, []string) {
	named := map[string]int{}
	projects := map[string]int{}
	var tops []entry.Entry                // what the map can list: every declaration but a member or a field
	members := map[string][]entry.Entry{} // a type's members, by ownerKey
	for e := range src.All() {
		projects[e.Project]++
		if e.Kind == entry.KindFile || e.Test || fieldLike(e.Kind) {
			continue
		}
		named[e.Name]++
		if k, ok := ownerKey(e); ok {
			members[k] = append(members[k], slim(e))
			continue
		}
		tops = append(tops, slim(e))
	}
	share := func(e entry.Entry) float64 { return float64(reachFiles(e, reach)) / float64(named[e.Name]) }
	pre := make(map[string]float64, len(tops))
	for _, e := range tops {
		v := share(e)
		for _, m := range members[typeKey(e)] {
			v += share(m)
		}
		pre[dedupKey(e)] = v
	}
	sort.SliceStable(tops, func(i, j int) bool {
		a, b := pre[dedupKey(tops[i])], pre[dedupKey(tops[j])]
		if a != b {
			return a > b
		}
		return before(tops[i], tops[j])
	})
	// A declaration line is some 50–150 bytes; four times as many as
	// could fit are counted exactly, so the exact count can reorder them.
	if n := 4 * budget / 50; len(tops) > n {
		tops = tops[:n]
	}
	type ranked struct {
		e       entry.Entry
		files   int
		members []string
	}
	var rs []ranked
	for _, e := range tops {
		if pre[dedupKey(e)] == 0 {
			break
		}
		files := query.Reaching(e, src, named[e.Name])
		type called struct {
			name  string
			files int
		}
		var ms []called
		for _, m := range members[typeKey(e)] {
			mf := query.Reaching(m, src, named[m.Name])
			for f := range mf {
				files[f] = true
			}
			if len(mf) > 0 {
				ms = append(ms, called{m.Name, len(mf)})
			}
		}
		if len(files) == 0 {
			continue
		}
		sort.SliceStable(ms, func(i, j int) bool {
			if ms[i].files != ms[j].files {
				return ms[i].files > ms[j].files
			}
			return ms[i].name < ms[j].name
		})
		var names []string
		for i, m := range ms {
			if i == maxMapMembers {
				break
			}
			names = append(names, m.name)
		}
		rs = append(rs, ranked{e, len(files), names})
	}
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].files != rs[j].files {
			return rs[i].files > rs[j].files
		}
		return before(rs[i].e, rs[j].e)
	})
	// A name a directory declares twice with the same kind — one file
	// per build tag, say — reaches the same files twice: it is printed
	// once. And a directory's lines stop at maxMapPerDir, so the budget
	// shows more of the tree than its single busiest directory.
	var decls []output.MapDecl
	twice := map[string]bool{}
	perDir := map[string]int{}
	for _, r := range rs {
		dir := path.Dir(r.e.Path)
		k := dir + "\x00" + r.e.Name + "\x00" + r.e.Kind
		if twice[k] || perDir[dir] == maxMapPerDir {
			continue
		}
		twice[k] = true
		perDir[dir]++
		decls = append(decls, output.MapDecl{Path: r.e.Path, Line: r.e.Line, Kind: r.e.Kind, Name: r.e.Name, Files: r.files, Doc: r.e.Doc, Members: r.members})
	}
	var projs []string
	if len(projects) > 1 {
		names := make([]string, 0, len(projects))
		for p := range projects {
			names = append(names, p)
		}
		sort.Slice(names, func(i, j int) bool {
			if projects[names[i]] != projects[names[j]] {
				return projects[names[i]] > projects[names[j]]
			}
			return names[i] < names[j]
		})
		for _, p := range names {
			projs = append(projs, fmt.Sprintf("%s %d", p, projects[p]))
		}
		if len(projs) > maxMapProjects {
			projs = append(projs[:maxMapProjects], fmt.Sprintf("+%d more", len(names)-maxMapProjects))
		}
	}
	return decls, projs
}

// maxMapPerDir is how many declarations of one directory the map lists.
const maxMapPerDir = 5

// maxMapMembers is how many of a type's members the map names: its most
// called ones.
const maxMapMembers = 4

// fieldLike reports whether a kind is a member that holds a value
// rather than one that is called — Go's field, TypeScript's property,
// an enum's member: only calls and the uses of constants and variables
// are indexed, so nothing says who reaches one.
func fieldLike(kind string) bool {
	return kind == "field" || kind == "property" || kind == "member"
}

// ownerKey is a member's type, as directory and name: Go's receiver, or
// the pair after the file's shared one whatever a language calls it (as
// calleesOf reads it). ok is false for a declaration with no owner.
func ownerKey(e entry.Entry) (string, bool) {
	for i, p := range e.Position {
		if (p.Name == "receiver" || i == 1) && p.Value != "" {
			return path.Dir(e.Path) + "\x00" + strings.TrimPrefix(p.Value, "*"), true
		}
	}
	return "", false
}

// typeKey is the key ownerKey gives the members of the type e declares.
func typeKey(e entry.Entry) string {
	return path.Dir(e.Path) + "\x00" + e.Name
}

// dedupKey identifies a declaration among the map's candidates.
func dedupKey(e entry.Entry) string {
	return e.Path + "\x00" + e.Name + "\x00" + e.Kind + "\x00" + strconv.Itoa(e.Line)
}

// maxMapProjects caps the projects line: the layout already says what
// the top of the tree is.
const maxMapProjects = 8

// reachFiles is the files calling e's name — or, for a constant or a
// variable, calling or using it.
func reachFiles(e entry.Entry, reach map[string]index.Reach) int {
	r := reach[e.Name]
	if e.Kind == "const" || e.Kind == "var" {
		return r.Sites
	}
	return r.Calls
}

// before is the map's tie order: the longer declaration first, then
// path, line and name.
func before(a, b entry.Entry) bool {
	la, lb := a.EndLine-a.Line, b.EndLine-b.Line
	if la != lb {
		return la > lb
	}
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Name < b.Name
}

// slim keeps what ranking and the map's line need of an entry, so the
// candidates held across the index are small.
func slim(e entry.Entry) entry.Entry {
	return entry.Entry{Path: e.Path, Name: e.Name, Kind: e.Kind, Project: e.Project, Doc: e.Doc,
		Position: e.Position, Line: e.Line, EndLine: e.EndLine}
}

// quiet points standard error at the null device: map's errors go to
// the usage log only, since a hook's standard error is shown to the
// person and a map that could not be made is not their concern.
func quiet() {
	if f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		stderr.w = f
	}
}
