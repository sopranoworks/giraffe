---
name: find-code
description: Finds code in this repository and answers in the same step — where something is defined, what calls a function or uses a value, what implements an interface, which file handles something, whether a feature or name exists at all. Use it every time you are about to look for code, before grep, find, ls or an Explore agent, and again for each next thing you look for.
when_to_use: Asked as "where is X defined", "find X", "what calls X", "who uses X", "what implements X", "is there an X", "which file handles X", "how does X work, show me the code"; and as the first step of a change or a fix ("change how X is limited", "fix X", "add X to Y") when X has to be found before it can be changed.
argument-hint: <words to find>
allowed-tools: Bash(giraffe *)
---

# find-code

Every time you need to find code in this repository — where a name is
defined, what calls it, what implements it, whether something exists —
ask this skill with the words to find (`/find-code <words>`), or run
`giraffe find <words>` in Bash. Do it for every such lookup in the task,
not only the first: the next name a result leads you to is another
`giraffe find`. Keep grep for text in a file you already know, for logs
and for test output.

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

The answer for the words this skill was asked with:

!`giraffe find "$ARGUMENTS" 2>&1 | grep -v '^usage: giraffe ' || echo '(no words were given)'`
