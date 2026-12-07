package typescript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// decls extracts src as the file at p and returns its declarations,
// rendered one per line as "kind name line-end scope exported owner".
func decls(t *testing.T, p, src string) ([]string, []entry.Entry, []entry.Call) {
	t.Helper()
	es, cs, handled, err := Extract(scanner.WithContent(p, []byte(src)), "proj", nil)
	if !handled || err != nil {
		t.Fatalf("Extract(%s) handled=%v err=%v", p, handled, err)
	}
	if es[0].Kind != entry.KindFile || es[0].Lang != langName {
		t.Fatalf("first entry = %+v, want the file's own entry", es[0])
	}
	var out []string
	for _, e := range es[1:] {
		owner := ""
		if len(e.Position) > 1 {
			owner = " " + e.Position[1].Name + "=" + e.Position[1].Value
		}
		out = append(out, fmt.Sprintf("%s %s %s %s %v%s", e.Kind, e.Name, e.LineRange(), e.Scope, e.Exported, owner))
	}
	return out, es[1:], cs
}

func want(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("declarations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDeclarationKinds(t *testing.T) {
	got, _, _ := decls(t, "a.ts", `export function f(a: number): number { return a }
function g() {}
export class C<T> extends Base<T> implements I {
  static count = 0
  private readonly x: Map<string, number> = new Map<string, number>()
  #secret = 1
  constructor(private y: number) { super() }
  get size(): number { return this.x.size }
  set size(v: number) {}
  protected run(): void {}
}
export interface I {
  name: string
  run(): void
}
type Alias<T> = { a: T } | ((x: T) => T)
export enum E { A, B = 2, C = "c" }
export namespace N {
  export function h() {}
  const k = 1
}
declare module "m" {
  export const v: number
}
export const arrow = (x: number) => x * 2
let a = 1, b = 2
var { p, q: r } = obj
`)
	want(t, got,
		"function f 1 exported true",
		"function g 2 module false",
		"class C 3-11 exported true",
		"property count 4 public true class=C",
		"property x 5 private false class=C",
		"property #secret 6 private false class=C",
		"constructor constructor 7 public true class=C",
		"accessor size 8 public true class=C",
		"accessor size 9 public true class=C",
		"method run 10 protected false class=C",
		"interface I 12-15 exported true",
		"property name 13 public true interface=I",
		"method run 14 public true interface=I",
		"type Alias 16 module false",
		"enum E 17 exported true",
		"member A 17 public true enum=E",
		"member B 17 public true enum=E",
		"member C 17 public true enum=E",
		"namespace N 18-21 exported true",
		"function h 19 exported true namespace=N",
		"const k 20 module false namespace=N",
		"module m 22-24 exported true",
		"const v 23 exported true namespace=m",
		"const arrow 25 exported true",
		"let a 26 module false",
		"let b 26 module false",
		"var p 27 module false",
		"var r 27 module false",
	)
}

// TestOverloads: a function's overload signatures and its
// implementation are one declaration, starting at the first signature.
func TestOverloads(t *testing.T) {
	got, es, _ := decls(t, "a.ts", `/** Parses. */
export function parse(s: string): number;
export function parse(s: number): number;
export function parse(s: any): number {
  return 0
}
class K {
  m(a: string): void;
  m(a: number): void;
  m(a: any) {}
}
`)
	want(t, got,
		"function parse 1-6 exported true",
		"class K 7-11 module false",
		"method m 8-10 public false class=K",
	)
	if es[0].Doc != "Parses." || es[0].LineText != "export function parse(s: string): number;" {
		t.Errorf("parse: doc %q, line text %q", es[0].Doc, es[0].LineText)
	}
}

func TestDocComments(t *testing.T) {
	_, es, _ := decls(t, "a.ts", `/**
 * Adds two numbers.
 * Second line.
 */
export function add() {}

// One line
// and another.
export const x = 1

/* not a doc comment */
export const y = 2

// a comment

export const z = 3
foo() // trailing
export const w = 4
`)
	got := map[string][3]string{}
	for _, e := range es {
		got[e.Name] = [3]string{e.Doc, e.DocText, e.LineRange()}
	}
	cases := map[string][3]string{
		"add": {"Adds two numbers.", "Adds two numbers.\nSecond line.", "1-5"},
		"x":   {"One line", "One line\nand another.", "7-9"},
		"y":   {"", "", "12"},
		"z":   {"", "", "16"},
		"w":   {"", "", "18"},
	}
	for name, w := range cases {
		if got[name] != w {
			t.Errorf("%s: doc, text, range = %q, want %q", name, got[name], w)
		}
	}
}

// TestCallSites: name-based call sites, read from the tokens; a member
// that is not called is not one.
func TestCallSites(t *testing.T) {
	_, _, cs := decls(t, "a.ts", `import { a } from "a"
export function run(x: Foo) {
  helper(x)
  x.method<string>(1).then(done)
  const y = obj.field
  new Thing()
  if (x) { return x?.opt() }
  function inner() {}
  const o = { m() {}, n: () => 1 }
  return generic<Map<string, number>>(y)
}
class C {
  go(): void { this.stop() }
}
`)
	var got []string
	for _, c := range cs {
		if c.Use {
			t.Errorf("%d %s: recorded as a use", c.Line, c.Name)
		}
		got = append(got, fmt.Sprintf("%d call %s via=%s in=%s", c.Line, c.Name, c.Via, c.In))
	}
	w := []string{
		"3 call helper via= in=run",
		"4 call method via=x in=run",
		"4 call then via=method in=run",
		"6 call Thing via= in=run",
		"7 call opt via=x in=run",
		"10 call generic via= in=run",
		"13 call stop via=this in=C.go",
	}
	if strings.Join(got, "\n") != strings.Join(w, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(w, "\n"))
	}
}

// TestBoundaries: where expressions and types meet declarations,
// the declaration still ends in the right place and
// the next one is found.
func TestBoundaries(t *testing.T) {
	got, _, _ := decls(t, "a.ts", `export const f = () => {
  return 1
}
export const g = (a: number = defaults(1, 2)): Promise<Map<string, () => void>> => a
export const re = /ab+c/g, div = a / b / c
class P {
  @Input({ required: true, alias: "x" }) name = "a" > "b" ? f(1) : g(2)
  @Output() changed = new EventEmitter<{ a: number, b: string }>()
  fn: (a: string) => { ok: boolean } = (a) => ({ ok: !!a })
  t = `+"`${a}/${b}`"+`
}
enum K { A = 1 << 2, B = A | 4, C = "x".length }
export type F = <T>(x: T) => T extends string ? { s: T } : never
export const last = 1
`)
	want(t, got,
		"const f 1-3 exported true",
		"const g 4 exported true",
		"const re 5 exported true",
		"const div 5 exported true",
		"class P 6-11 module false",
		"property name 7 public false class=P",
		"property changed 8 public false class=P",
		"property fn 9 public false class=P",
		"property t 10 public false class=P",
		"enum K 12 module false",
		"member A 12 public false enum=K",
		"member B 12 public false enum=K",
		"member C 12 public false enum=K",
		"type F 13 exported true",
		"const last 14 exported true",
	)
}

// TestTSX: JSX text, attributes and expressions are skipped exactly.
func TestTSX(t *testing.T) {
	got, _, cs := decls(t, "App.tsx", `export function App({ title }: Props) {
  return (
    <div className="a" onClick={() => go(1)}>
      Don't {title} & "quotes" // not a comment
      <>{items.map((i) => <Item key={i} />)}</>
    </div>
  )
}
export const Generic = <T,>(x: T) => x
export const last = 1
`)
	want(t, got,
		"function App 1-8 exported true",
		"const Generic 9 exported true",
		"const last 10 exported true",
	)
	var names []string
	for _, c := range cs {
		names = append(names, c.Name)
	}
	if strings.Join(names, " ") != "go map" {
		t.Errorf("calls = %v, want go map", names)
	}
}

// TestSyntaxErrorsKeepDeclarations: a broken body costs nothing outside
// it, and a file with errors is still handled. A bracket left open
// reads on as tokens: what comes before it is kept.
func TestSyntaxErrorsKeepDeclarations(t *testing.T) {
	got, _, _ := decls(t, "a.ts", `export function before() {}
export function broken() {
  const x = = ;
  if (x) { y ) }
}
export function after() {}
`)
	want(t, got,
		"function before 1 exported true",
		"function broken 2-5 exported true",
		"function after 6 exported true",
	)
	got, _, _ = decls(t, "b.ts", `export function before() {}
export function open() {
  if (x {
}
`)
	want(t, got, "function before 1 exported true")
}

func TestAmbient(t *testing.T) {
	got, _, _ := decls(t, "types.d.ts", `declare function f(): void
interface Window { x: number }
declare global {
  interface Array<T> { y(): T }
}
`)
	want(t, got,
		"function f 1 exported true",
		"interface Window 2 exported true",
		"property x 2 public true interface=Window",
		"interface Array 4 exported true",
		"method y 4 public true interface=Array",
	)
}

func TestHandles(t *testing.T) {
	for p, w := range map[string]bool{
		"a.ts": true, "a.mts": true, "a.cts": true, "a.d.ts": true, "a.tsx": true,
		"a.js": false, "a.json": false, "ts": false,
	} {
		if handles(p) != w {
			t.Errorf("handles(%q) = %v, want %v", p, !w, w)
		}
	}
}

func TestIsTestFile(t *testing.T) {
	for p, w := range map[string]bool{
		"a.test.ts": true, "src/a.spec.tsx": true, "src/__tests__/a.ts": true, "__tests__/b.ts": true,
		"a.ts": false, "testing.ts": false, "a.test-utils.ts": false, "spec.ts": false,
	} {
		if isTestFile(p) != w {
			t.Errorf("isTestFile(%q) = %v, want %v", p, !w, w)
		}
	}
	_, es, cs := decls(t, "x.spec.ts", "export function t() { run() }\n")
	if !es[0].Test || !cs[0].Test {
		t.Errorf("declaration and call in a spec file should carry test:true")
	}
}
