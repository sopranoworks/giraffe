---
name: find-code
description: Finds code in this repository and answers in the same step — where something is defined, what calls a function or uses a value, what implements an interface, which file handles something, whether a feature or name exists at all. Pass it the names, values or paths to find (`QuotaLedger 73519 internal/billing`), not a sentence. Use it every time you are about to look for code, before grep, find, ls or an Explore agent, and again for each next thing you look for.
when_to_use: Asked as "where is X defined", "find X", "what calls X", "who uses X" — pass X; "what implements X" — pass X, then its method names; "is there an X", "which file handles X", "how does X work, show me the code" — pass the names X would have, or its directory; and as the first step of a change or a fix ("change how X is limited", "fix X", "add X to Y") when X has to be found before it can be changed — pass X's names, values and paths (`ParseHeader 73519 cmd/worker`), not the sentence.
argument-hint: <name> <value> <path>
allowed-tools: Bash(giraffe *)
---

# find-code

This skill answers one lookup; its answer is at the end of this text.
For every lookup after it — where a name is defined, what calls it or
uses it, what implements it, whether a name or a file exists anywhere
in the repository — run `giraffe find <words>` in Bash, in place of
`grep -r`, `find -name` or `git ls-files | grep`. It goes into the
same Bash call as the commands around it:

    sed -n 40,90p internal/billing/ledger.go; giraffe find QuotaLedger ParseHeader

Calling this skill again works too, but repeats this text. Keep grep
for text in a file you already have open, for logs and for test output.

Pass names, values and paths, not a sentence. A sentence is taken as
its words: the punctuation at their edges and words like "the", "of" and
"in" are dropped, and names, numbers and paths are answered first — but
every other word of it is searched too, and fills the page.

What to ask, by what you are after — put every word you would try into
the one call:

- where X is defined, or whether X exists: `giraffe find X`, or
  `giraffe find X Y Z` for several words at once
- what calls a function X, or where a value X is read or set:
  `giraffe find X` — a function's result lists its `callers:`
  (file:line in the calling declaration), a variable's or constant's its
  `uses:`
- what implements an interface X: `giraffe find X`, then
  `giraffe find <its method names>` — every type that declares those
  methods is listed
- what a function's body goes on to call: the `calls:` under its result
- which declarations call X: `giraffe --query calls:X find`
- the next page of the same answer: `giraffe --page 2 find <the same words>`

Each result is one line, `name:<name> kind:<kind> path:<path> line:<A>-<B>`,
with its source line under it. `line:A-B` is the declaration's whole
extent: read exactly that (`sed -n 'A,Bp' <path>`, or Read with that
offset and limit), not the whole file. `none:` means no name, doc comment
or path holds the word; `text:` under it says where the word occurs in
the files' text, or that it occurs in none of them.

For a question about every declaration at once rather than one lookup —
every public member, what changed between two revisions, every caller
of every function — run `giraffe dump`, or `giraffe dump --rev <tag or
commit>` for a revision that is not checked out. It writes the
repository's parse as a ctags-like list to a file, one fact
per line in fixed tab-separated columns (declarations with their access,
signature and parameter types; calls; uses; implementations), and
prints the file's path: grep, cut, join or diff it, as two dumps of two
revisions diff. `giraffe dump --help` lists the columns.

The answer for the words this skill was asked with:

!`giraffe find "$ARGUMENTS" 2>&1 | grep -v '^usage: giraffe ' || echo '(no words were given)'`
