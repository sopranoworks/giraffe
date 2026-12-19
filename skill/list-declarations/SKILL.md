---
name: list-declarations
description: Lists every declaration of this repository, or of any git revision without checking it out — kind, owner, name, access, parameter types, signature and path:line — as giraffe's parse written to a file, one fact per line in tab-separated columns, with calls, uses and implementations as lines of their own, for grep, awk, join, sort or diff. For when the work needs all of them, or the same list at two revisions, rather than one thing found — an inventory, what differs between two revisions, every implementer of a type, every caller to change. The declarations come from the languages giraffe parses; every other file of the tree is still listed, and the printed line counts the files not parsed, so those can be checked by other means. A type left unwritten in the source is marked as such, not inferred. Use it instead of writing your own parser, extractor or grep script over the source.
allowed-tools: Bash(giraffe *)
---

# list-declarations

Run it in Bash, in the repository:

    giraffe dump                      # the work tree
    giraffe dump --rev <revision>     # any commit or branch, read from git's objects; nothing is checked out

Each writes one file (`.giraffe/dump.tsv`, or `.giraffe/dump-<commit>.tsv`
with `--rev`; `-o <file>` writes elsewhere). It prints the file's path
to stdout, and nothing else there, so `f=$(giraffe dump)` is the file.
To stderr it prints one tab-separated line: the file's line count, the
time taken, the files not parsed by extension, most first, and how many
were excluded:

    $ f=$(giraffe dump)        # f is .giraffe/dump.tsv; the line below is stderr
    12840 lines	0.6s	not parsed: 7 .txt, 5 .json, 1 submodule	excluded: 3 (1 by a path rule, 2 binary)

Declarations come only from the files of a language giraffe parses.
Every other file of the tree is still a `file` line, with `lang` empty
and the `read` column saying why it was not parsed; what changed in
those files is not in the list, so check them by other means — or say
that they were not checked. `--lang L`, `--path P` and
`--kind K` keep only the lines of that language, under that path, of
that kind.

The file's first line names the columns; every other line is one fact,
tab-separated, an empty column meaning it does not apply:

     1 fact       file | decl | impl | call | use (use lines: Go and Scala; TypeScript has calls only; Codebook neither)
     2 path       repository-relative
     3 line       decl: first line (its doc comment's, when it has one); call, use: the site's line
     4 end        decl: last line
     5 lang       the language: go, typescript, scala, codebook
     6 kind       the language's own word: func, method, class, interface, type, ...
     7 owner      decl: the types it is declared in, outermost first, joined by "."
                  call, use: the declaration the site is in; impl: the implementing type
     8 name       decl: its name; call: the name called; use: the name used; impl: the type
                  implemented or extended (Go: interfaces a type's methods satisfy; Scala:
                  extends, with; TypeScript: extends, implements)
     9 access     decl: as the language writes it (public, private, protected, exported, ...)
    10 exported   1 if usable from outside its package or module
    11 params     decl: parameter types, one (...) per parameter list
    12 signature  decl: the declaration up to its body, comments dropped, spacing
                  normalised — parameters and result type, a value's or field's type
                  when written (not its initializer), a type's header with its
                  parents, a type alias whole (Go: an interface whole, a field's tag)
    13 via        call, use: what the site is qualified by; impl (Go): where the interface is declared
    14 test       1 in a test file
    15 project    the project the file belongs to
    16 position   decl: language positions, name=value;...
    17 size, 18 decls   file: bytes, declarations in it (0 when parsed and none)
    19 text       decl: its own source line; call, use: the site's line
    20 doc        decl: its doc comment, newlines written \n
    21 read       file: parsed; unparsed (no parser for its language, or it
                  could not be read); excluded (a path rule); binary; link;
                  submodule (another repository's files)
    22 typed      decl: written if it states its type (a function's result type,
                  a value's type); unwritten if the language let it be left out
                  and it was — giraffe does not infer it; empty for a kind with
                  no type of its own (class, interface, type alias, ...)
    23 body       decl: a hash of its initializer or body, from its tokens:
                  layout and comments do not change it; empty when it has none
    24 blob       file: the git blob id of its content (in the work tree, of the
                  current content, so an uncommitted change shows; a submodule's
                  commit); two dumps show which files were added, removed or changed

The order depends only on the facts, so two dumps of the same tree are
byte-identical. `giraffe dump --help` prints the same list.

The same declarations at two revisions, without line numbers so that
code that only moved does not show:

    a=$(giraffe dump --rev <older revision>)
    b=$(giraffe dump)
    for f in "$a" "$b"; do grep '^decl' "$f" | cut -f2,6-12,22,23 | sort > "$f.decl"; done
    diff "$a.decl" "$b.decl"

A line only in the first file is a declaration removed or changed; only
in the second, added or changed. No output means the two lists are the
same — for the files that were parsed. A pair that differs only in
`body` changed its initializer or body: when `typed` is `written`, its
type did not change with it; when it is `unwritten`, the type may have
changed and no column can show it — open those at both revisions:

    diff "$a.decl" "$b.decl" | grep -E 'unwritten.[0-9a-f]*$'

The files that were not parsed and that were added, removed or changed
between the two revisions, with their `read` value — the changes the
declaration list cannot show:

    for f in "$a" "$b"; do grep '^file' "$f" | cut -f2,21,24 | grep -v '[[:space:]]parsed[[:space:]]' | sort > "$f.files"; done
    diff "$a.files" "$b.files" | grep '^[<>]'

A path only after `<` was removed, only after `>` added, after both
changed. Check each of them by other means, or name it as not checked.
