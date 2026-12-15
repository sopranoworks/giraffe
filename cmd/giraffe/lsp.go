package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/query"
)

// giraffe lsp: a language server over stdio that answers
// from giraffe's own index, so Claude Code's LSP tool — a tool the agent
// already has — asks giraffe. It answers only what that tool sends:
//
//	workspace/symbol                 declarations whose names hold the query as a word
//	textDocument/definition          the declarations of the name at the position
//	textDocument/references          the sites giraffe attributes to that declaration
//	textDocument/implementation      for an interface, the types that declare every one of its methods
//	textDocument/prepareCallHierarchy, callHierarchy/incomingCalls, callHierarchy/outgoingCalls
//	                                 from giraffe's call sites
//	textDocument/hover               the declaration's line and its doc comment
//	textDocument/documentSymbol      the declarations of the file
//
// Every answer is name-based, as find's are. The position is read as a
// name from the file on disk; that name's declarations are the index's
// entries called so, narrowed by the qualifier before it (x.Name: the
// declarations x names, as a receiver, a type or a package) and then by
// the file and directory the position is in. A type-aware server tells
// overloads, shadowed names and same-named methods on unrelated types
// apart, which this does not; it also knows uses giraffe does not record
// (an unqualified constant's uses inside its own package).
// Implementations are found by method names: a type implements an
// interface here when it declares a method of every name the interface
// lists, signatures unchecked and embedded interfaces not expanded.
//
// Every other request is answered with the protocol's "method not found",
// never a guess, and no diagnostics are ever sent. Notifications —
// didOpen, didChange, didSave, didClose, configuration — are read and
// dropped: the index is refreshed from the files on disk, as find
// refreshes it, at every request.
//
// The index is opened, refreshed and closed for each request, as one
// find call does, so the server never holds the store a find in the same
// repository needs. Requests are answered one at a time; one that has
// waited lspBound for the index — a first build of a large repository —
// is answered with an error that says so, and the build goes on in the
// server for the next request.

// lspBound is how long a request waits for the index.
var lspBound = 20 * time.Second

// lspErr is a JSON-RPC error.
type lspErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeRequestFailed  = -32803
)

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *lspErr         `json:"error,omitempty"`
}

// rpcReply is a response; Result is always present, null included.
type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result"`
}

type rpcFailure struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   *lspErr         `json:"error"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}

type symbolInformation struct {
	Name          string      `json:"name"`
	Kind          int         `json:"kind"`
	Location      lspLocation `json:"location"`
	ContainerName string      `json:"containerName,omitempty"`
}

type callHierarchyItem struct {
	Name           string   `json:"name"`
	Kind           int      `json:"kind"`
	Detail         string   `json:"detail,omitempty"`
	URI            string   `json:"uri"`
	Range          lspRange `json:"range"`
	SelectionRange lspRange `json:"selectionRange"`
	Data           *itemRef `json:"data,omitempty"`
}

// itemRef is how a call hierarchy item names its declaration again when
// the client hands it back: by name, file and starting line.
type itemRef struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

type incomingCall struct {
	From       callHierarchyItem `json:"from"`
	FromRanges []lspRange        `json:"fromRanges"`
}

type outgoingCall struct {
	To         callHierarchyItem `json:"to"`
	FromRanges []lspRange        `json:"fromRanges"`
}

type textDocumentPosition struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position lspPosition `json:"position"`
	Context  struct {
		IncludeDeclaration bool `json:"includeDeclaration"`
	} `json:"context"`
}

// lspServer is one session's server: the repository root it answers for
// and the worker that runs requests one at a time.
type lspServer struct {
	root string
	jobs chan lspJob
	out  *bufio.Writer
}

type lspJob struct {
	msg  rpcMsg
	done chan lspAnswer
}

type lspAnswer struct {
	result any
	err    *lspErr
}

// runLSP serves the protocol on stdin and stdout until exit or the end
// of input.
//
// install does not offer it: Claude Code starts a language server on an
// edit and wants diagnostics after edits, and this one answers lookups
// from the index and gives none, so it is not the server that slot is for.
func runLSP(ctx context.Context) int {
	s := &lspServer{jobs: make(chan lspJob), out: bufio.NewWriter(os.Stdout)}
	s.root, _ = os.Getwd()
	go s.work(ctx)
	in := bufio.NewReaderSize(os.Stdin, 1<<16)
	for {
		body, err := readFrame(in)
		if err != nil {
			return 0
		}
		var m rpcMsg
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		if len(m.ID) == 0 { // a notification
			if m.Method == "exit" {
				return 0
			}
			continue
		}
		switch m.Method {
		case "initialize":
			s.initialize(m.Params)
			s.reply(m.ID, initializeResult(), nil)
		case "shutdown":
			s.reply(m.ID, nil, nil)
		default:
			res, err := s.dispatch(m)
			s.reply(m.ID, res, err)
		}
	}
}

// initialize takes the root the client names — its first workspace
// folder, else its rootUri — as the repository answered for; the
// server's own directory otherwise.
func (s *lspServer) initialize(raw json.RawMessage) {
	var p struct {
		RootURI          string `json:"rootUri"`
		WorkspaceFolders []struct {
			URI string `json:"uri"`
		} `json:"workspaceFolders"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	uri := p.RootURI
	if len(p.WorkspaceFolders) > 0 {
		uri = p.WorkspaceFolders[0].URI
	}
	if dir, err := pathOf(uri); err == nil {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			s.root = dir
		}
	}
}

// dispatch hands a request to the worker and waits for its answer, at
// most lspBound; past that the worker goes on and the request is told so.
func (s *lspServer) dispatch(m rpcMsg) (any, *lspErr) {
	if !supported(m.Method) {
		return nil, &lspErr{Code: codeMethodNotFound, Message: "giraffe lsp does not answer " + m.Method}
	}
	j := lspJob{msg: m, done: make(chan lspAnswer, 1)}
	timer := time.NewTimer(lspBound)
	defer timer.Stop()
	select {
	case s.jobs <- j:
	case <-timer.C:
		return nil, boundErr()
	}
	select {
	case a := <-j.done:
		return a.result, a.err
	case <-timer.C:
		return nil, boundErr()
	}
}

func boundErr() *lspErr {
	return &lspErr{Code: codeRequestFailed, Message: fmt.Sprintf("giraffe: the index was not ready within %s (a first build of this repository is still running); ask again shortly", lspBound)}
}

func supported(method string) bool {
	switch method {
	case "workspace/symbol", "textDocument/definition", "textDocument/references", "textDocument/implementation",
		"textDocument/hover", "textDocument/documentSymbol", "textDocument/prepareCallHierarchy",
		"callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		return true
	}
	return false
}

// work answers requests one at a time, each against an index refreshed
// for it and closed after it.
func (s *lspServer) work(ctx context.Context) {
	for j := range s.jobs {
		j.done <- s.answer(ctx, j.msg)
	}
}

func (s *lspServer) answer(ctx context.Context, m rpcMsg) (a lspAnswer) {
	defer func() {
		if v := recover(); v != nil {
			a = lspAnswer{err: &lspErr{Code: codeRequestFailed, Message: fmt.Sprintf("giraffe: %v", v)}}
		}
	}()
	if err := os.Chdir(s.root); err != nil {
		return lspAnswer{err: &lspErr{Code: codeRequestFailed, Message: "giraffe: " + err.Error()}}
	}
	// A refresh has the ceiling a find has none of here (the session's
	// context has no deadline): ten minutes, past which the request
	// fails and the next one tries again.
	rctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	st, code := buildSearchState(rctx)
	defer func() {
		for _, st := range st.stores {
			_ = st.Close()
		}
	}()
	if code != 0 {
		return lspAnswer{err: &lspErr{Code: codeRequestFailed, Message: "giraffe: the index could not be opened in " + s.root}}
	}
	q := &lspQuery{st: st, files: map[string][]string{}}
	res, err := q.handle(m.Method, m.Params)
	return lspAnswer{result: res, err: err}
}

func initializeResult() any {
	return map[string]any{
		"capabilities": map[string]any{
			// Claude Code sends didOpen and didChange whatever this says;
			// giraffe reads the files from disk, so it asks for nothing.
			"textDocumentSync":        0,
			"definitionProvider":      true,
			"referencesProvider":      true,
			"hoverProvider":           true,
			"documentSymbolProvider":  true,
			"workspaceSymbolProvider": true,
			"implementationProvider":  true,
			"callHierarchyProvider":   true,
		},
		"serverInfo": map[string]any{"name": "giraffe", "version": version()},
	}
}

func (s *lspServer) reply(id json.RawMessage, result any, err *lspErr) {
	var b []byte
	if err != nil {
		b, _ = json.Marshal(rpcFailure{JSONRPC: "2.0", ID: id, Error: err})
	} else {
		b, _ = json.Marshal(rpcReply{JSONRPC: "2.0", ID: id, Result: result})
	}
	fmt.Fprintf(s.out, "Content-Length: %d\r\n\r\n", len(b))
	s.out.Write(b)
	s.out.Flush()
}

// readFrame reads one message: headers, a blank line, Content-Length
// bytes of body.
func readFrame(r *bufio.Reader) ([]byte, error) {
	n := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
			n, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	if n < 0 {
		return nil, errors.New("no Content-Length")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

// lspQuery is one request's view of the index and of the files it reads.
type lspQuery struct {
	st    searchState
	files map[string][]string // absolute path → lines
}

func (q *lspQuery) handle(method string, raw json.RawMessage) (any, *lspErr) {
	switch method {
	case "workspace/symbol":
		var p struct {
			Query string `json:"query"`
		}
		if json.Unmarshal(raw, &p) != nil {
			return nil, badParams()
		}
		return q.workspaceSymbol(p.Query), nil
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		var p struct {
			Item callHierarchyItem `json:"item"`
		}
		if json.Unmarshal(raw, &p) != nil {
			return nil, badParams()
		}
		d, ok := q.itemDecl(p.Item)
		if !ok {
			return []any{}, nil
		}
		if method == "callHierarchy/incomingCalls" {
			return q.incoming(d), nil
		}
		return q.outgoing(d), nil
	}
	var p textDocumentPosition
	if json.Unmarshal(raw, &p) != nil {
		return nil, badParams()
	}
	file, err := pathOf(p.TextDocument.URI)
	if err != nil {
		return nil, badParams()
	}
	if method == "textDocument/documentSymbol" {
		return q.documentSymbols(file), nil
	}
	name, via, ok := q.nameAt(file, p.Position)
	if !ok {
		if method == "textDocument/hover" {
			return nil, nil
		}
		return []any{}, nil
	}
	decls := q.declarations(name, via, file)
	switch method {
	case "textDocument/definition":
		return q.locations(decls), nil
	case "textDocument/references":
		return q.references(decls, name, p.Context.IncludeDeclaration), nil
	case "textDocument/implementation":
		// A method named inside an interface's body is that interface's
		// method, which the index (Go's) may not hold as an entry.
		if iface, ok := q.interfaceAround(file, p.Position.Line+1, name); ok {
			return q.locations(q.implementers(iface, q.methodNames(iface), name)), nil
		}
		return q.implementations(decls), nil
	case "textDocument/hover":
		return q.hover(name, decls), nil
	case "textDocument/prepareCallHierarchy":
		var items []callHierarchyItem
		for _, d := range decls {
			if d.Role == entry.RoleCall && d.Kind != entry.KindFile {
				items = append(items, q.item(d))
			}
		}
		if items == nil {
			return nil, nil
		}
		return items, nil
	}
	return nil, &lspErr{Code: codeMethodNotFound, Message: "giraffe lsp does not answer " + method}
}

func badParams() *lspErr { return &lspErr{Code: codeInvalidParams, Message: "giraffe: invalid params"} }

func pathOf(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return "", fmt.Errorf("not a file URI: %s", uri)
	}
	return filepath.Clean(u.Path), nil
}

func uriOf(abs string) string {
	return (&url.URL{Scheme: "file", Path: abs}).String()
}

// abs is the file an entry's repo-relative path names, in the first root
// that has it.
func (q *lspQuery) abs(rel string) string {
	for _, r := range q.st.roots {
		p := filepath.Join(r.dir, filepath.FromSlash(rel))
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if len(q.st.roots) > 0 {
		return filepath.Join(q.st.roots[0].dir, filepath.FromSlash(rel))
	}
	return rel
}

// rel is an absolute file's path relative to the root that holds it.
func (q *lspQuery) rel(abs string) string {
	for _, r := range q.st.roots {
		if p, err := filepath.Rel(r.dir, abs); err == nil && !strings.HasPrefix(p, "..") {
			return filepath.ToSlash(p)
		}
	}
	return filepath.ToSlash(abs)
}

func (q *lspQuery) lines(abs string) []string {
	if l, ok := q.files[abs]; ok {
		return l
	}
	b, err := os.ReadFile(abs)
	var l []string
	if err == nil && !isBinary(b) {
		l = strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	}
	q.files[abs] = l
	return l
}

func identByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// nameAt reads the identifier at a position from the file on disk, and
// the identifier before it when a dot joins them (x.Name: x).
func (q *lspQuery) nameAt(abs string, p lspPosition) (name, via string, ok bool) {
	ls := q.lines(abs)
	if p.Line < 0 || p.Line >= len(ls) {
		return "", "", false
	}
	line := ls[p.Line]
	i := byteOffset(line, p.Character)
	if i >= len(line) || !identByte(line[i]) {
		if i > 0 && i <= len(line) && identByte(line[i-1]) {
			i--
		} else {
			return "", "", false
		}
	}
	start, end := i, i
	for start > 0 && identByte(line[start-1]) {
		start--
	}
	for end < len(line) && identByte(line[end]) {
		end++
	}
	name = line[start:end]
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		return "", "", false
	}
	if start > 0 && line[start-1] == '.' {
		e := start - 1
		b := e
		for b > 0 && identByte(line[b-1]) {
			b--
		}
		via = line[b:e]
	}
	return name, via, true
}

// byteOffset turns an LSP character (UTF-16 code units) into a byte
// offset in line.
func byteOffset(line string, char int) int {
	units := 0
	for i, r := range line {
		if units >= char {
			return i
		}
		units += len(utf16.Encode([]rune{r}))
	}
	return len(line)
}

// character turns a byte offset in line into UTF-16 code units.
func character(line string, off int) int {
	if off > len(line) {
		off = len(line)
	}
	n := 0
	for _, r := range line[:off] {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}

// declarations are the index's declarations called name, narrowed: by
// what via names, else by the file the name is in, else by its
// directory; all of them when nothing narrows.
func (q *lspQuery) declarations(name, via, abs string) []entry.Entry {
	var all []entry.Entry
	seen := map[string]bool{}
	for e := range q.st.entries.Candidates(name) {
		if e.Kind == entry.KindFile || e.Name != name {
			continue
		}
		k := e.Path + "\x00" + e.LineRange()
		if seen[k] {
			continue
		}
		seen[k] = true
		all = append(all, e)
	}
	sortEntries(all)
	if len(all) <= 1 {
		return all
	}
	if via != "" {
		var byVia []entry.Entry
		for _, e := range all {
			if namesPositionValue(e, via) || strings.EqualFold(path.Base(path.Dir(e.Path)), via) {
				byVia = append(byVia, e)
			}
		}
		if len(byVia) > 0 {
			return byVia
		}
	}
	rel := q.rel(abs)
	var sameFile, sameDir []entry.Entry
	for _, e := range all {
		switch {
		case e.Path == rel:
			sameFile = append(sameFile, e)
		case path.Dir(e.Path) == path.Dir(rel):
			sameDir = append(sameDir, e)
		}
	}
	if via == "" {
		if len(sameFile) > 0 {
			return sameFile
		}
		if len(sameDir) > 0 {
			return sameDir
		}
	}
	return all
}

func namesPositionValue(e entry.Entry, v string) bool {
	for _, p := range e.Position {
		if p.Value == v {
			return true
		}
	}
	return false
}

func sortEntries(es []entry.Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		if es[i].Test != es[j].Test {
			return !es[i].Test
		}
		if es[i].Path != es[j].Path {
			return es[i].Path < es[j].Path
		}
		return es[i].Line < es[j].Line
	})
}

// declRange is the range of a declaration's name on its own line: the
// line LineText is, within the declaration's extent.
func (q *lspQuery) declRange(e entry.Entry) lspRange {
	ls := q.lines(q.abs(e.Path))
	line := e.Line - 1
	if e.Line < 1 {
		line = 0
	}
	if e.LineText != "" {
		for i := max(e.Line-1, 0); i < len(ls) && i <= max(e.EndLine-1, e.Line-1); i++ {
			if strings.TrimSpace(ls[i]) == e.LineText {
				line = i
				break
			}
		}
	}
	return nameRange(ls, line, e.Name)
}

// nameRange is the range of name as a whole word on the given line, or
// the line's start when it is not there.
func nameRange(ls []string, line int, name string) lspRange {
	if line < 0 || line >= len(ls) {
		return lspRange{Start: lspPosition{Line: max(line, 0)}, End: lspPosition{Line: max(line, 0)}}
	}
	text := ls[line]
	off := wordIndex(text, name)
	if off < 0 {
		return lspRange{Start: lspPosition{Line: line}, End: lspPosition{Line: line}}
	}
	return lspRange{
		Start: lspPosition{Line: line, Character: character(text, off)},
		End:   lspPosition{Line: line, Character: character(text, off+len(name))},
	}
}

// wordIndex is the byte offset of name in text where it is a whole
// identifier, -1 when it is nowhere so.
func wordIndex(text, name string) int {
	for from := 0; from <= len(text); {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return -1
		}
		i += from
		before := i == 0 || !identByte(text[i-1])
		after := i+len(name) >= len(text) || !identByte(text[i+len(name)])
		if before && after {
			return i
		}
		from = i + 1
	}
	return -1
}

func (q *lspQuery) location(e entry.Entry) lspLocation {
	return lspLocation{URI: uriOf(q.abs(e.Path)), Range: q.declRange(e)}
}

func (q *lspQuery) locations(es []entry.Entry) []lspLocation {
	out := []lspLocation{}
	for _, e := range es {
		out = append(out, q.location(e))
	}
	return out
}

func (q *lspQuery) callLocation(c entry.Call) lspLocation {
	abs := q.abs(c.Path)
	return lspLocation{URI: uriOf(abs), Range: nameRange(q.lines(abs), c.Line-1, c.Name)}
}

// references are the sites the index attributes to each declaration,
// once each, the declarations themselves first when asked for.
func (q *lspQuery) references(decls []entry.Entry, name string, withDecl bool) []lspLocation {
	out := []lspLocation{}
	seen := map[string]bool{}
	add := func(l lspLocation) {
		k := l.URI + "\x00" + strconv.Itoa(l.Range.Start.Line) + ":" + strconv.Itoa(l.Range.Start.Character)
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	if withDecl {
		for _, d := range decls {
			add(q.location(d))
		}
	}
	for _, d := range decls {
		for _, c := range query.References(d, q.st.entries) {
			add(q.callLocation(c))
		}
	}
	return out
}

func (q *lspQuery) workspaceSymbol(text string) []symbolInformation {
	out := []symbolInformation{}
	text = strings.TrimSpace(text)
	if text == "" {
		return out
	}
	lw := strings.ToLower(text)
	seen := map[string]bool{}
	for _, e := range query.Search(q.st.entries, text, nil) {
		if e.Kind == entry.KindFile || !(strings.EqualFold(e.Name, text) || query.ContainsWord(e.Name, lw)) {
			continue
		}
		k := e.Path + "\x00" + e.Name + "\x00" + e.LineRange()
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, q.symbol(e))
		if len(out) == maxWorkspaceSymbols {
			break
		}
	}
	return out
}

// maxWorkspaceSymbols bounds a workspace/symbol answer, ranked as find
// ranks: the LSP tool prints every one it is given.
const maxWorkspaceSymbols = 100

func (q *lspQuery) symbol(e entry.Entry) symbolInformation {
	return symbolInformation{Name: e.Name, Kind: symbolKind(e), Location: q.location(e), ContainerName: container(e)}
}

// container is what holds a declaration: its owner (a receiver, a type,
// a class), else its file's position (a package).
func container(e entry.Entry) string {
	if len(e.Position) > 1 {
		return e.Position[len(e.Position)-1].Value
	}
	if len(e.Position) == 1 {
		return e.Position[0].Value
	}
	return ""
}

func (q *lspQuery) documentSymbols(abs string) []symbolInformation {
	rel := q.rel(abs)
	var es []entry.Entry
	for e := range q.st.entries.All() {
		if e.Path == rel && e.Kind != entry.KindFile {
			es = append(es, e)
		}
	}
	sortEntries(es)
	out := []symbolInformation{}
	for _, e := range es {
		out = append(out, q.symbol(e))
	}
	return out
}

func (q *lspQuery) hover(name string, decls []entry.Entry) any {
	if len(decls) == 0 {
		return nil
	}
	var b strings.Builder
	for i, d := range decls {
		if i == 3 {
			fmt.Fprintf(&b, "\n%d more declarations of %s\n", len(decls)-3, name)
			break
		}
		if i > 0 {
			b.WriteString("\n---\n\n")
		}
		fmt.Fprintf(&b, "```%s\n%s\n```\n", d.Lang, d.LineText)
		if d.DocText != "" {
			b.WriteString("\n" + d.DocText + "\n")
		}
		fmt.Fprintf(&b, "\n%s:%s %s", d.Path, d.LineRange(), d.Kind)
		if c := container(d); c != "" {
			fmt.Fprintf(&b, " in %s", c)
		}
		b.WriteString("\n")
	}
	return map[string]any{"contents": map[string]any{"kind": "markdown", "value": b.String()}}
}

// LSP symbol kinds.
const (
	skFile        = 1
	skModule      = 2
	skNamespace   = 3
	skClass       = 5
	skMethod      = 6
	skProperty    = 7
	skField       = 8
	skConstructor = 9
	skEnum        = 10
	skInterface   = 11
	skFunction    = 12
	skVariable    = 13
	skConstant    = 14
	skStruct      = 23
	skTypeParam   = 26
)

func symbolKind(e entry.Entry) int {
	switch e.Kind {
	case "func", "function":
		return skFunction
	case "method":
		return skMethod
	case "field":
		return skField
	case "property", "accessor", "member":
		return skProperty
	case "const":
		return skConstant
	case "var", "let":
		return skVariable
	case "class":
		return skClass
	case "interface":
		return skInterface
	case "enum":
		return skEnum
	case "constructor":
		return skConstructor
	case "module":
		return skModule
	case "namespace":
		return skNamespace
	case "type":
		switch {
		case interfaceLike(e):
			return skInterface
		case strings.Contains(e.LineText, " struct"):
			return skStruct
		}
		return skClass
	case entry.KindFile:
		return skFile
	}
	return skVariable
}

func callableKind(kind string) bool {
	switch kind {
	case "func", "function", "method", "constructor", "accessor":
		return true
	}
	return false
}

// interfaceLike is a declaration that declares an interface: a kind the
// language calls interface, or a type whose declaration line says so.
func interfaceLike(e entry.Entry) bool {
	if e.Kind == "interface" {
		return true
	}
	return e.Kind == "type" && regexp.MustCompile(`\binterface\s*\{`).MatchString(e.LineText)
}

// owner is the declaration a member belongs to, as its position names
// it, keyed by directory; "" for a declaration that is no member.
func owner(e entry.Entry) string {
	if len(e.Position) < 2 {
		return ""
	}
	return path.Dir(e.Path) + "\x00" + e.Position[len(e.Position)-1].Value
}

var methodLine = regexp.MustCompile(`^\s*([A-Za-z_$][\w$]*)\s*[(<?]`)

// methodNames are the methods an interface declares: its members in the
// index (TypeScript's), else the names its body's lines begin a call
// shape with (Go's, which the index does not hold as members).
func (q *lspQuery) methodNames(iface entry.Entry) []string {
	key := path.Dir(iface.Path) + "\x00" + iface.Name
	names := map[string]bool{}
	for e := range q.st.entries.All() {
		if owner(e) == key && e.Path == iface.Path {
			names[e.Name] = true
		}
	}
	if len(names) == 0 {
		ls := q.lines(q.abs(iface.Path))
		start := q.declRange(iface).Start.Line
		for i := start + 1; i < len(ls) && i < iface.EndLine; i++ {
			if m := methodLine.FindStringSubmatch(ls[i]); m != nil {
				names[m[1]] = true
			}
		}
	}
	out := make([]string, 0, len(names))
	for n := range names {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// interfaceAround is the interface declared in the file whose body the
// 1-based line is in, when it lists a method called name.
func (q *lspQuery) interfaceAround(abs string, line int, name string) (entry.Entry, bool) {
	rel := q.rel(abs)
	for e := range q.st.entries.All() {
		if e.Path != rel || !interfaceLike(e) || line <= q.declRange(e).Start.Line+1 || line > e.EndLine {
			continue
		}
		for _, n := range q.methodNames(e) {
			if n == name {
				return e, true
			}
		}
	}
	return entry.Entry{}, false
}

// implementations: for an interface, the types that declare a method of
// every name it lists; for a method of an interface, that method on each
// of those types. Anything else has none giraffe can name.
func (q *lspQuery) implementations(decls []entry.Entry) []lspLocation {
	out := []lspLocation{}
	for _, d := range decls {
		iface, method := d, ""
		if !interfaceLike(d) {
			if len(d.Position) < 2 {
				continue
			}
			ownerName := d.Position[len(d.Position)-1].Value
			found := false
			for _, o := range q.declarations(ownerName, "", q.abs(d.Path)) {
				if path.Dir(o.Path) == path.Dir(d.Path) && interfaceLike(o) {
					iface, method, found = o, d.Name, true
					break
				}
			}
			if !found {
				continue
			}
		}
		names := q.methodNames(iface)
		if len(names) == 0 {
			continue
		}
		for _, impl := range q.implementers(iface, names, method) {
			out = append(out, q.location(impl))
		}
	}
	return out
}

// implementers are the declarations of the types whose members include
// every one of names (or, with method set, that member of each).
func (q *lspQuery) implementers(iface entry.Entry, names []string, method string) []entry.Entry {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	have := map[string]map[string]bool{}
	members := map[string]entry.Entry{}
	ifaceKey := path.Dir(iface.Path) + "\x00" + iface.Name
	for e := range q.st.entries.All() {
		k := owner(e)
		if k == "" || k == ifaceKey || !want[e.Name] || !(callableKind(e.Kind) || e.Kind == "property" || e.Kind == "field") {
			continue
		}
		if have[k] == nil {
			have[k] = map[string]bool{}
		}
		have[k][e.Name] = true
		if e.Name == method {
			members[k] = e
		}
	}
	var keys []string
	for k, set := range have {
		if len(set) == len(want) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []entry.Entry
	for _, k := range keys {
		if method != "" {
			out = append(out, members[k])
			continue
		}
		dir, name, _ := strings.Cut(k, "\x00")
		var typ *entry.Entry
		for e := range q.st.entries.Candidates(name) {
			if e.Name == name && path.Dir(e.Path) == dir && len(e.Position) < 2 && e.Kind != entry.KindFile && !callableKind(e.Kind) {
				typ = &e
				break
			}
		}
		if typ != nil {
			out = append(out, *typ)
		}
	}
	return out
}

func (q *lspQuery) item(d entry.Entry) callHierarchyItem {
	l := q.location(d)
	full := lspRange{Start: lspPosition{Line: max(d.Line-1, 0)}, End: lspPosition{Line: max(d.EndLine-1, d.Line-1, 0)}}
	return callHierarchyItem{
		Name: d.Name, Kind: symbolKind(d), Detail: container(d), URI: l.URI,
		Range: full, SelectionRange: l.Range,
		Data: &itemRef{Name: d.Name, Path: d.Path, Line: d.Line},
	}
}

// itemDecl is the declaration a call hierarchy item names.
func (q *lspQuery) itemDecl(it callHierarchyItem) (entry.Entry, bool) {
	ref := it.Data
	if ref == nil {
		abs, err := pathOf(it.URI)
		if err != nil {
			return entry.Entry{}, false
		}
		ref = &itemRef{Name: it.Name, Path: q.rel(abs), Line: -1}
	}
	var best *entry.Entry
	for e := range q.st.entries.Candidates(ref.Name) {
		if e.Name != ref.Name || e.Path != ref.Path || e.Kind == entry.KindFile {
			continue
		}
		if ref.Line == e.Line || ref.Line < 0 && it.SelectionRange.Start.Line+1 >= e.Line && it.SelectionRange.Start.Line+1 <= max(e.EndLine, e.Line) {
			return e, true
		}
		if best == nil {
			best = &e
		}
	}
	if best != nil {
		return *best, true
	}
	return entry.Entry{}, false
}

// inName is how a call site's In names the declaration d: Owner.Name for
// a member, Name for anything else.
func inName(d entry.Entry) string {
	if len(d.Position) > 1 {
		return d.Position[len(d.Position)-1].Value + "." + d.Name
	}
	return d.Name
}

// incoming are d's call sites (calls, not uses), grouped by the
// declaration each is in.
func (q *lspQuery) incoming(d entry.Entry) []incomingCall {
	type group struct {
		from   callHierarchyItem
		ranges []lspRange
	}
	var order []string
	groups := map[string]*group{}
	for _, c := range query.References(d, q.st.entries) {
		if c.Use {
			continue
		}
		k := c.Path + "\x00" + c.In
		g := groups[k]
		if g == nil {
			g = &group{from: q.enclosing(c)}
			groups[k] = g
			order = append(order, k)
		}
		g.ranges = append(g.ranges, q.callLocation(c).Range)
	}
	out := []incomingCall{}
	for _, k := range order {
		out = append(out, incomingCall{From: groups[k].from, FromRanges: groups[k].ranges})
	}
	return out
}

// enclosing is the item for the declaration a call site is in, or for
// its file when it is at the top level or giraffe cannot place it.
func (q *lspQuery) enclosing(c entry.Call) callHierarchyItem {
	if c.In != "" {
		ownerName, name, isMember := strings.Cut(c.In, ".")
		if !isMember {
			name, ownerName = ownerName, ""
		}
		for e := range q.st.entries.Candidates(name) {
			if e.Name != name || e.Path != c.Path || e.Kind == entry.KindFile {
				continue
			}
			if ownerName != "" && !namesPositionValue(e, ownerName) {
				continue
			}
			return q.item(e)
		}
	}
	abs := q.abs(c.Path)
	r := lspRange{Start: lspPosition{Line: max(c.Line-1, 0)}, End: lspPosition{Line: max(c.Line-1, 0)}}
	return callHierarchyItem{Name: path.Base(c.Path), Kind: skFile, URI: uriOf(abs), Range: r, SelectionRange: r}
}

// outgoing are the declarations d's body calls that giraffe can place
// (query.WithCalls, its bounded few), with the lines in the body that
// call each.
func (q *lspQuery) outgoing(d entry.Entry) []outgoingCall {
	e := query.WithCalls(d, q.st.entries)
	in := inName(d)
	sites := map[string][]lspRange{}
	for _, c := range q.st.entries.CallsIn(d.Path) {
		if c.In == in && !c.Use {
			sites[c.Name] = append(sites[c.Name], q.callLocation(c).Range)
		}
	}
	out := []outgoingCall{}
	for _, callee := range e.Calls {
		var target *entry.Entry
		for c := range q.st.entries.Candidates(callee.Name) {
			if c.Name == callee.Name && c.Path == callee.Path && c.LineRange() == callee.Line {
				target = &c
				break
			}
		}
		if target == nil {
			continue
		}
		ranges := sites[callee.Name]
		if ranges == nil {
			ranges = []lspRange{q.declRange(d)}
		}
		out = append(out, outgoingCall{To: q.item(*target), FromRanges: ranges})
	}
	return out
}

// lspGuard keeps anything but the protocol off standard output while
// the server runs: giraffe's own stdout recorder is pointed at stderr.
func lspGuard() {
	stdout = &recorder{w: os.Stderr}
}
