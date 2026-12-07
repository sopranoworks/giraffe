# giraffe's TypeScript grammar

giraffe reads TypeScript with a grammar of its own, derived from
tree-sitter-typescript. It follows current TypeScript
where declarations occur, and reads bodies, expressions and types only as
balanced runs of tokens. It is kept in three layers.

## Layer 1: upstream, pinned and untouched

`package.json` and `package-lock.json` pin, from the npm registry:

| package | version | licence |
|---|---|---|
| tree-sitter-typescript | 0.23.2 | MIT |
| tree-sitter-javascript | 0.25.0 | MIT |
| tree-sitter-cli | 0.27.0 | MIT |

tree-sitter-typescript 0.23.2 asks for tree-sitter-javascript ^0.23.1;
the `overrides` entry gives it 0.25.0 instead, which layer 2's first
TypeScript patch is written against. The lock file is npm's (npm creates
it; npmgo, which installs from it, does not). The CLI's npm package
downloads its binary in an install script, which npmgo does not run, so
`regenerate.sh` downloads the release binary for the pinned version
itself and checks it against `tree-sitter-cli.sha256`, the digests
GitHub publishes for the release.

## Layer 2: fixes for current syntax

`patches/javascript/` and `patches/typescript/`: one patch per change,
applied in name order over layer 1, each beginning with the change, its
source and its reason. Together they replay one combination of pull
requests and fork commits of tree-sitter-typescript and
tree-sitter-javascript, with giraffe's own fixes. Two of the
combination's commits are not carried: they turn grammar.js into an ES
module and change no syntax.

Layers 1 and 2 make the *full grammar*.

## Layer 3: the cut

`derived/common/derive.js` overrides the full grammar's rules through
tree-sitter's grammar inheritance (`grammar(full, { rules: … })`);
`derived/typescript/grammar.js` and `derived/tsx/grammar.js` apply it to
each dialect. The full grammar's files are not edited.

What giraffe reads is kept: the statements a declaration can be; class,
interface and enum bodies and their members' headers; namespaces and
modules; binding names. What it does not read is cut to a balanced run of
tokens: function and method bodies, initialisers, type annotations and
aliases, heritage clauses, type parameters and arguments, decorator
arguments, template substitutions, JSX expressions, and every statement
that is not a declaration or an import. Two structures giraffe does not
read are kept for files with errors: import statements, and the
parameter lists of declarations (each parameter's type and default are
runs). Without them, a missing `)` in a signature or a half-typed import
read the rest of the file as one run. What to cut was decided by recording,
every rule on the path from the root to each
declaration giraffe extracts and every node it reads; what to keep was
decided by checking the derived grammar's declarations and call sites
against the full grammar's. The equivalence test
(`../equiv_test.go`) keeps that check on a fixed sample.

A run alternates operands and operators, because the lexer depends on the
position: `/` after an operand divides and anywhere else opens a regular
expression; in TSX a `<` where an operand starts opens JSX; automatic
semicolon insertion is asked for only after an operand. A body holds no
`export`, so a body left open by a missing `}` ends in an error there, not
at the end of the file. The lexer is upstream's: strings, template
literals and their `${…}`, comments, regular expressions and JSX text are
skipped exactly.

## Regenerating

    ./regenerate.sh           # regenerate and install
    ./regenerate.sh --check   # regenerate and compare with what is committed

It needs Go (to run npmgo, pinned in the script), curl, gunzip, git (for
`git apply`) and a POSIX shell, and no Node: the CLI evaluates grammar.js
with its built-in JavaScript runtime (`--js-runtime native`). That runtime
does not resolve package names, so the script points
tree-sitter-typescript's one `require` of tree-sitter-javascript at its
path; nothing else is changed. Work files go to `build/` (ignored), or
`$GIRAFFE_GRAMMAR_WORK`.

It writes `../tsgrammar/` — the derived grammar's `parser_typescript.c`
and `parser_tsx.c`, upstream's external scanner (`scanner.h`, with layer
2's changes) behind each dialect's scanner functions, the one header they
include, upstream's licence files — and records each file's sha256 in
`generated.sha256`. These files are committed: cgo compiles them, and a
`go install` fetches no grammar and runs no generator. They sit in the
package directory, so Go's build cache sees a change to any of them.
`../tsgrammar/generated_test.go` checks them against `generated.sha256`,
and, with `GIRAFFE_GRAMMAR_CHECK=1`, runs `regenerate.sh --check`.

It also writes the full grammar's C into `../tsfull/` (not committed),
which `go test -tags giraffe_full` builds for the equivalence test against
the full grammar itself; `-run TestEquivalenceFull -update` records the
full grammar's results in `../testdata/equiv/full.golden.json`.
