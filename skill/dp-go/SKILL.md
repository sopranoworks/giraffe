---
name: go
description: Implement or refactor a task the way this repository already does things — find the existing code first, follow it or reuse it, and report what was followed. Typed by the person as /dp:go <task>.
disable-model-invocation: true
argument-hint: <task>
allowed-tools: Bash(giraffe *)
---

```!
giraffe --stdin find <<'GIRAFFE_TASK'
$ARGUMENTS
GIRAFFE_TASK
```

The page above is giraffe's answer for the words of the task: the
declarations, files and call sites in this repository that match them,
each with its path and `line:A-B`. Read it before anything else.

# /dp:go — implement by following what is already here

The task is the text after `/dp:go`. Do it the way this repository
already does the same kind of thing, and reuse what is already here
instead of writing a second copy. These steps hold for the whole task,
not only for its start; the earlier ones matter most.

`giraffe find <words>` answers where code is: pass names, values,
paths and the words the code would use, several in one call
(`giraffe find QuotaLedger 73519 internal/billing`). Each result gives
`path` and `line:A-B` (read it with `sed -n 'A,Bp' path`), and under a
function its `callers:`, under a constant or variable its `uses:`,
under an interface what implements it. A word nothing holds is looked
for in the files' text, and the answer says where it is or that it is
nowhere. Run it in Bash, beside the other commands of the same step.
Use grep for text inside a file you already have open.

## 1. Before writing anything: find the pattern to follow

Find how the repository already does the same kind of thing as the
task — the same kind of option, endpoint, check, store, command,
error, test:

    giraffe find <kind> <words of the task>

Read one or two of the closest results whole, with `sed -n 'A,Bp'`.
They are the pattern: their names, file placement, error handling,
tests and doc comments are what the new code looks like. Where the
code around the change already has a way of doing something, that way
wins over any general rule.

## 2. Before adding a function or a type: check it is not already there

    giraffe find <what it does> <the noun> <a synonym> <the verb>

Two or three words for the same thing (`fetch get load`,
`job task work`): the index cannot know which word the author chose.
Open each plausible candidate and decide, in one line each, why it is
or is not reused. If it exists elsewhere, extend it or move it where
both can use it; a second copy is not written. If reusing it is out of
this task's reach, say so in the report, with the alternative taken.

Use the repository's own term for a concept, not a synonym, and one
type per concept: a second struct that must be kept in sync with an
existing one is the existing one.

## 3. Before changing a signature, an interface or a type: list who depends on it

    giraffe find <name>

`callers:`, `uses:` and what implements it are every place the change
reaches. Change them all in the same commit, and run their tests.

## 4. When refactoring: find the duplicates to merge

    giraffe find <name of the logic> <its key words>

Every near-copy found is merged into one place, or named in the report
with why it stays. A third copy is never added.

## 5. Checks on the code written

- Before hand-writing a retry loop, a cache, a state flag, a background
  worker, a registry, a callback list or a switch on a kind field,
  find how the repository already does it (`giraffe find retry
  backoff`, `giraffe find cache evict`, …) and follow that.
- No interface, hook or option without a second implementation or a
  test that substitutes there today.
- No boolean parameter that selects behaviour; two behaviours are two
  functions or one named mode.
- No copied block of more than about five lines; extract it or name its
  source in the report.
- No literal used twice without a name; no error dropped without a
  one-line reason; no dead or commented-out code.
- Every new exported name gets one doc line saying what it is for.
- If the change does not fit the existing structure — it needs a new
  flag or special case in an existing function, a near-copy, or a
  caller learning a callee's internals — say so in the report: the
  mismatch, the change that would fit, and what was done instead.
- Run the language's formatter and linter.

## 6. Tests, then the report

Write or extend tests the way the neighbouring tests are written, and
run them for every package the change touched.

End with a short report:

```
Followed:  <path:line> — <what was taken from it>
Reused:    <path:line> — <what was called or extended instead of written>
Checked:   <giraffe find words> — <what was found, and why not reused>
Callers:   <the places a changed signature reached, all updated>
Mismatch:  <none, or the mismatch and what was done>
Tests:     <the commands run and their result>
```
