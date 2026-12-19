// Package entry defines the one abstraction giraffe is built around: the
// type that represents a single index entry.
// Every language module's contract is "produce values of this type";
// the type's fields, the attributes printed in a result line, and the
// attribute names --query accepts are one vocabulary with one definition.
package entry

import (
	"path"
	"strconv"
	"strings"
)

// Entry is one fact in the index: one declaration, addressable by its
// attributes.
//
// Path, Name, Kind and Project are the four common attributes: always
// present, for every language. Position holds the language-specific
// position — module, crate, namespace, package — as named pairs rather
// than fixed fields, so adding a language never changes this type.
type Entry struct {
	Path    string // repo-relative filesystem path
	Name    string // symbol name
	Kind    string // declaration kind, in the language's own vocabulary
	Project string // repository / project root this entry belongs to
	Doc     string // first line of the declaration's documentation; "" if undocumented

	// DocText is the declaration's whole documentation as the language
	// module read it, its lines separated by "\n"; Doc
	// is its first line. A search matches the whole of it, and a result
	// prints the line of it the search words are on: what a comment
	// says beyond its first line — the error a call returns, the cause
	// a drop is reported under — is as much what the declaration is for
	// as the first line is. "" when undocumented, and for any language
	// without an extractor, which has no declarations at all.
	DocText string

	// Ext is the file extension, without the leading dot ("go", "h",
	// "md"). A fact about every file, requiring no judgement
	// — always present, unlike Lang below.
	Ext string

	// Lang is the language's own name ("go", "c++", "python", unmapped
	// — the same treatment kind and scope already get), present
	// only when it is known: a registered extractor's own name, or an
	// assignment the operator wrote (index.LoadExtensions — its own
	// file now, .giraffe/exclude before it).
	// "" when neither applies — not a placeholder value. An earlier
	// version shipped "none" as a placeholder and withdrew it, since it delivered
	// neither visibility nor a narrowing axis. Absence is itself
	// information, the convention already used for a missing
	// language position.
	Lang string

	// Scope is displayed as-is; its values are the language's own
	// vocabulary ("exported"/"package" for Go, something else for a
	// later language) and are never enumerated or compared against here
	// (the same reason kind's values stay native). The
	// language module decides the word; this package only carries it.
	Scope string

	// Exported reports whether the declaration is referenceable from
	// outside its own module — the boolean judgement required
	// in place of matching Scope against a fixed value. query.Search
	// uses it, not Scope, to decide cross-project visibility and
	// ranking, so a second language's different visibility vocabulary
	// (Java's four levels, Rust's four) never has to be shoehorned into
	// two strings here.
	Exported bool

	Position []Position // language position; nil for files with no language structure

	// Owner is the path of the types a declaration is nested in,
	// outermost first, joined by "." ("Outer.Inner"), for a language
	// module that reads nested types (Scala, Codebook); "" for a
	// top-level declaration and for a module that does not set it,
	// whose owner, when it has one, is its second Position pair.
	Owner string
	// OwnerIsPackage reports that the owner of a declaration is a
	// package, not a type (a TypeScript namespace or module, a Scala
	// package object): the declaration is then one of that package's
	// top-level names, though Owner and the Position pair still say
	// where it is written. false for a module that does not set it.
	OwnerIsPackage bool
	// Signature is the declaration up to its body — modifiers, name,
	// type and value parameters, result type, extends clause — with
	// comments and annotations dropped and whitespace normalised,
	// so two revisions of a declaration compare equal
	// when only its layout changed. "" for a module that does not set it.
	Signature string
	// Params is the declaration's parameter types, one parenthesised
	// list per parameter list, whitespace removed — "(Int,String)" then
	// "(ExecutionContext)" for two lists: what tells overloads of one
	// name apart. "" for a declaration with no list.
	Params string
	// Extends is the types a declaration names as its parents — Scala's
	// extends and with — each written as Signature writes a type.
	// Nil when it names none.
	Extends []string
	// Typed says whether the declaration states its type:
	// TypeWritten when it does — a function's result type, a
	// value's type —, TypeUnwritten when the language lets it be left
	// out and it was, so that only the compiler knows it; "" for a kind
	// with no type of its own (a class, an interface, a type alias). Each
	// language module documents which kinds get which value.
	Typed string
	// Body is a short hash of the declaration's initializer or body
	// (BodyHash), from its tokens with comments and layout left out, so
	// two revisions of a declaration hash alike when only its layout or
	// comments changed; "" when it has none.
	Body string

	// Role is what a site that names the declaration does to it, in
	// words every language shares (the Role constants): the language
	// module sets it from its own kinds, and no common code reads the
	// kind's words to tell. "" is RoleCall.
	Role string

	// Size is the file's byte size on disk, and DeclCount the number of
	// declarations extracted from it (0 when no language module found
	// any). Both are facts about the *file*, not the declaration, so
	// they are only ever meaningful on a Kind==KindFile entry — a
	// caller deciding whether to open a file directly or narrow it
	// first (with --query, or with grep) wants exactly this.
	// Size prints on every file result;
	// DeclCount only when it discriminates.
	// Left zero-valued on declaration entries; nothing reads them there.
	Size      int64
	DeclCount int
	// SyntaxErrors is how many syntax errors the language module's
	// parser reported in the file, for a module whose parser reports
	// them (Codebook's); the declarations it still read are listed.
	// Only meaningful on a Kind==KindFile entry; 0 elsewhere.
	SyntaxErrors int

	// Line is the 1-based source line the declaration's range starts
	// at: its doc comment's first line when it has one directly above
	// it, else the declaration's own line (an earlier version had the
	// range start at the declaration). LineText is the declaration's
	// own line's text, trimmed of surrounding whitespace
	// — the signature, never the doc,
	// so it may sit a few lines below Line: a caller can discard a
	// candidate from these facts without opening the file, the same way
	// `struct X {` and `v := X.New` answer the same name search
	// differently. Zero/empty on a Kind==KindFile entry, which addresses
	// no specific line — absence is the correct encoding,
	// never a placeholder.
	Line     int
	LineText string

	// EndLine is the 1-based source line the declaration ends on,
	// inclusive: the closing brace of a func or a
	// struct, the last line of a multi-line const or var, Line itself
	// for an undocumented declaration that fits on one line. With Line
	// it is the declaration's whole extent, doc included, absolute
	// within Path — a member's range lies inside its owner's but is not
	// expressed relative to it — so a caller hands the two numbers to
	// `sed -n 'A,Bp'` with no arithmetic: a start line alone cannot
	// aim sed. Zero, like Line,
	// on a file entry.
	EndLine int

	// Test reports whether this declaration (or file) lives in a test
	// file — a language module's own judgement, the way Exported is
	// (Go's "_test.go" convention). False is the
	// default and the common case, printed as test:true only when true
	// (the absence-is-information rule). Test files are indexed like
	// any other file; this is the fact that lets a caller tell the two
	// apart without knowing a language's own naming convention.
	Test bool
	// Callers is where this declaration's name is called from:
	// every Call in the index whose Name is this entry's, ordered
	// by query for the reader, closest evidence first. A fact about the
	// name, not the declaration — matching is by name alone, never by
	// resolved type, so a same-named method on another receiver is
	// listed too, at the same false-positive cost ## source already
	// carries for an exact name; each line is a place to open, not a
	// claim about what calls what. Not part of the entry's own stored
	// shape: a call in file A is a fact about a name declared in B, held
	// by the index under the name and attached at query time, so a
	// change to A never rewrites B's entries. Nil when nothing
	// calls the name, or for a file entry — absence, as everywhere here.
	// It holds only the sites attributed to this
	// declaration (query.attributeCallers); CallersElsewhere counts the
	// name's other sites, which are not this declaration's to show.
	Callers []Call
	// CallersElsewhere is how many of the name's call sites were not
	// attributed to this declaration: a site qualified
	// by something else, or bare and in another directory or beside
	// another declaration of the name; printing five of them said
	// nothing about the declaration under them. Display only, like
	// Callers; 0 when every site is this declaration's own.
	CallersElsewhere int
	// Members are the declarations whose language position names this
	// one as their owner, in its own directory: a type's
	// methods and fields, which a reader handed the type otherwise opens
	// its file to see. Display only, attached at query time like
	// Callers (query.WithMembers); nil when nothing names it.
	Members []Entry
	// Implementers are, for an interface, the types whose methods
	// include every method the interface declares by name.
	// Matched by method names alone, like Callers; display only,
	// attached at query time; nil for anything else.
	Implementers []Entry
	// Calls holds the declarations this entry's body calls:
	// each name the body calls that the index declares, resolved
	// to the declaration the call reaches (query.calleesOf), in the
	// order the body first calls them, a bounded few,
	// put on the page before the body is opened.
	// Attached at query time from the file's own call sites (Call.In),
	// like Callers; nil for a file entry, or a body that calls nothing
	// the index can place.
	Calls []Callee
	// CallsMore counts the names the body calls that Calls does not
	// show: past its cap, or declared in more places than the call can
	// be told among.
	CallsMore int
	// Foreign marks an entry from a root other than the invocation's own
	// (query.Foreign stamps it): the one place
	// where hiding of unexported declarations still applies. Within the home
	// root nothing is hidden — a repository holding several modules is
	// one codebase to whoever searches it. Display and search state
	// only, never stored.
	Foreign bool
}

// Call is one call site: the place in Path, at Line, where Name is
// called. Via is the identifier the call is qualified
// by, when it has one — the last name before the dot —
// the one fact a
// call site carries about what it calls, recorded so a reader shown a
// bounded list gets the sites that name the declaration's own type
// first (query.orderCallers). A language module produces these
// alongside its entries, one per (Name, Line) in a file; the index
// holds them under the name. Whether the call is itself in a test file
// is not a fact of Call: Path already carries it (Go's own "_test.go"
// convention, visible on the printed site the same way it is on any
// other path), so no second field would say anything Path does not.
type Call struct {
	Path string
	Name string
	Line int
	Via  string
	// Test is whether the calling file is a test file, the language
	// module's own judgement as Entry.Test is:
	// tests are indexed too, and a call from one is listed
	// after every call from the code.
	Test bool
	// Text is the call's own line, trimmed of surrounding whitespace,
	// printed instead of re-derived. The line the
	// call's parenthesis is on, not the whole call expression.
	Text string
	// In names the declaration the call is inside - a method as
	// Type.Name, a function as Name, "" at package level:
	// who calls, which is the question a call site answers
	// and a reader otherwise opens the file to learn.
	In string
	// Use is a site where the name is selected but not called:
	// a field read or set, its address taken, a
	// package's name referred to. A function's sites are its calls; a
	// field's are its uses, and where a name is both, a page lists
	// calls under callers: and uses under uses:.
	Use bool
	// Self is whether Via is the receiver of the declaration the site
	// lies in: the receiver variable of a Go method (`o` in
	// `func (o *T) Run`), `this` in TypeScript or Scala. A site
	// qualified by its own receiver reaches the members of that
	// declaration's owner.
	Self bool
}

// Callee is a declaration a body calls, as Entry.Calls lists it: the
// name as called and where the index declares it — Line as the
// declaration's result line prints it (LineRange), so the line a page
// shows is one a reader can paste after --query or open with sed.
type Callee struct {
	Name string
	Path string
	Line string
}

// Place is the site as a result line prints it and --query callers:
// matches it: path:line, paste-ready.
func (c Call) Place() string {
	return c.Path + ":" + strconv.Itoa(c.Line)
}

// What a site naming a declaration does to it.
const (
	// RoleCall: a call reaches it (a function, a method, a class that
	// `new` constructs, a value that holds a function). The unset value.
	RoleCall = ""
	// RoleValue: a constant or a variable, whose uses
	// as well as its calls are its sites.
	RoleValue = "value"
	// RoleData: a member that holds a value and is reached only through
	// a qualifier (a Go field, a TypeScript property, an enum's member).
	RoleData = "data"
	// RoleType: a type, an interface, an enum, a namespace or a module,
	// which no call reaches.
	RoleType = "type"
	// RoleSingleton: a single object that is called but is not
	// constructed (Scala's object).
	RoleSingleton = "singleton"
)

// OwnerPath is what e is declared in, whether a type or a package:
// Owner when the language module sets it, else the value of its second
// Position pair (a Go method's receiver, a TypeScript class or
// namespace); "" for a top-level declaration and for a file.
func (e Entry) OwnerPath() string {
	if e.Kind == KindFile {
		return ""
	}
	if e.Owner != "" {
		return e.Owner
	}
	if len(e.Position) > 1 {
		return e.Position[1].Value
	}
	return ""
}

// OwnerType is the type e is declared in: OwnerPath, except "" when the
// owner is a package (OwnerIsPackage).
func (e Entry) OwnerType() string {
	if e.OwnerIsPackage {
		return ""
	}
	return e.OwnerPath()
}

// Member reports whether the language module records a type that e is
// declared in.
func (e Entry) Member() bool { return e.OwnerType() != "" }

// LineRange is the one value the line attribute carries — printed on a
// result line as line:<LineRange>, and what --query line:<value>
// compares against — so what a caller copies from an answer is what
// the filter matches (the paste-ready rule, kept over a value that
// is no longer a single number). "17-62" for a declaration spanning
// lines 17 to 62 (doc included), "19" for an undocumented one that
// fits on its line, "" for an entry that addresses no line at all (a
// file entry).
func (e Entry) LineRange() string {
	switch {
	case e.Line <= 0:
		return ""
	case e.EndLine > e.Line:
		return strconv.Itoa(e.Line) + "-" + strconv.Itoa(e.EndLine)
	default:
		return strconv.Itoa(e.Line)
	}
}

// Position is one named language-position pair, e.g. {"module",
// "internal/retry"} for Go. Absence of a language position is information
// and is represented by a nil Position slice, never a placeholder
// value.
type Position struct {
	Name  string
	Value string
}

// FileEntry returns filePath's own entry: a file is a
// search target addressed by its own name, not by any declaration
// inside it, so every language module that handles a file needs this
// same construction — the golang module for the file it parses, and
// the generic module for a file no other module claims (it is
// not a fallback mechanism, not a special case, but a language module
// like any other). lang is the
// value this file's own Lang attribute should carry ("" for none —
// absence, not a placeholder). Size and DeclCount are left
// zero; index.Refresh fills them in from facts only it has (the
// freshness stat already taken this call, and the count of whatever
// declarations were extracted alongside this entry).
func FileEntry(filePath, project, lang string) Entry {
	base := path.Base(filePath)
	ext := path.Ext(base)
	return Entry{
		Path:     filePath,
		Name:     strings.TrimSuffix(base, ext),
		Kind:     KindFile,
		Project:  project,
		Ext:      strings.TrimPrefix(ext, "."),
		Lang:     lang,
		Exported: true,
	}
}

// KindFile is the Kind value for an entry representing a file itself,
// not a declaration inside it (a file name resists naming
// drift better than a symbol name, and is a search target of its own).
// A common constant, not a language-specific one like Scope's values:
// every language module's files can produce one the same
// way, via the scanner's own file list, not per-language judgement.
const KindFile = "file"
