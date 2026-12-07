# giraffe

## What giraffe is

giraffe is a code search tool for coding agents. In a large codebase it points an agent at the files and declarations it needs, so the agent spends fewer tokens and fewer round trips finding them. It is a search, not a duplicate checker: the agent asks `giraffe find <words>` and gets back matching declarations and files with exact line ranges, and a function's call sites.

## Status at v0.1.0

Implemented:

- `giraffe find <words>` over declaration names, doc comments, paths and call sites, tests included. A word that no name, doc comment or path contains is looked up in the text of the files, and the answer says where it is, or that it is nowhere.
- `--query` to narrow a search by attribute (`path:`, `project:`, `callers:`, `calls:` and others that result lines print), and `--page` for the next page.
- `giraffe prepare` to build or refresh the index; a search builds or refreshes it by itself when needed. A refresh re-reads only what changed.
- Repositories made of several Go modules, and extra roots listed in `.giraffe/roots`.
- `giraffe install` and `giraffe update`, which put giraffe's skill where coding agents read it.
- A local usage log (off with one setting).

**Go and TypeScript are the languages with a declaration extractor** (TypeScript: `.ts`, `.mts`, `.cts`, `.d.ts` and `.tsx`). Files in any other language are indexed as files only: a search can find them by path and by the text in them, but giraffe does not read their declarations.

## Install

    go install github.com/sopranoworks/giraffe/cmd/giraffe@latest

This needs a Go toolchain and a C compiler: giraffe reads TypeScript with tree-sitter, which cgo compiles from C. The binary lands in `$(go env GOPATH)/bin`, which should be on your `PATH`.

- **Linux:** gcc or clang on the `PATH` (on Debian and Ubuntu, `sudo apt install build-essential`). cgo is on by default when a compiler is found; if `CGO_ENABLED=0` is set in your environment, unset it.
- **macOS:** the Xcode Command Line Tools (`xcode-select --install`), which provide clang.

## Install the skill

Agents learn about giraffe from its skill, so the skill has to be installed. The skill is built into the `giraffe` binary. It is called `find-code`: in Claude Code, invoking it with the words to find — `/find-code <words>`, or the agent's own Skill call — runs `giraffe find` on them and hands back the answer with the skill's guidance in the same step. Codex shows the guidance; the agent then runs `giraffe find` itself.

    giraffe install                      every agent below, global; lists where it will write and asks y/n
    giraffe install --agent claude       one agent
    giraffe install --local              for this repository only (the repository root, from git)
    giraffe install --global             for every repository (the default)
    giraffe install --path <dir>         write <dir>/SKILL.md, for an agent not listed
    giraffe update                       refresh the skill wherever giraffe installed it

With no `--agent` and no `--path`, `giraffe install` writes for every agent, after listing the files it will write and asking y/n. If a skill is already at a destination, giraffe shows it and asks before overwriting. `--global` and `--local` conflict with each other, and neither goes with `--path`; `--path` does not go with `--agent`.

Built-in agents, and where the skill goes (the file is always `SKILL.md` in a directory called `find-code`):

| `--agent` | `--global` (default) | `--local` |
|---|---|---|
| `claude` | `~/.claude/skills/find-code/SKILL.md` | `<repository root>/.claude/skills/find-code/SKILL.md` |
| `codex` | `~/.agents/skills/find-code/SKILL.md` | `<repository root>/.agents/skills/find-code/SKILL.md` |

Codex's destinations are from its documentation of skills (<https://developers.openai.com/codex/skills>): `$HOME/.agents/skills` for a user, `$REPO_ROOT/.agents/skills` for a repository.

giraffe keeps a list of what it installed, with a content hash of each file, in `~/.config/giraffe/installs.json`. `giraffe update` drops entries whose file is gone (a deleted skill is never recreated), lists what it will rewrite and the files you changed by hand separately, and asks once. It also looks in every agent's destinations for a giraffe skill that is not on the list and offers to add it. The skill was called `giraffe`, in a directory of that name, before it was `find-code`: `giraffe update` writes the `find-code` skill beside such a skill at a built-in agent's destination and removes the old one (`giraffe install` writes the new name only, and says the old one is still there). A destination you configured keeps its path. `giraffe`, `giraffe --help` and `giraffe prepare` say in one line when an installed skill is out of date.

giraffe never writes `AGENTS.md`, `CLAUDE.md` or any other instruction file of yours.

### Other agents

Add an agent in `~/.config/giraffe/agents` (`$XDG_CONFIG_HOME/giraffe/agents` if that variable is set). One agent per line: a name, the directory that receives `SKILL.md` for a global install, and the same for a local install, relative to the repository root. Put a path with spaces in double quotes; `#` starts a comment.

    # name     global                        local
    myagent    ~/.myagent/skills/find-code   .myagent/skills/find-code

Then `giraffe install --agent myagent` works, and `giraffe install` with no options includes it. A configured agent named `claude` or `codex` replaces that built-in's destinations.

## Use

The agent runs `giraffe find <words>`; you rarely type it yourself.

    giraffe find station tallies crate count
    giraffe --query 'path:internal/ project:station' find Totalize
    giraffe --page 2 find station tallies crate count

- The first search builds the index. It creates a `.giraffe/` working directory at the repository root, and that directory ignores itself: giraffe writes `.giraffe/.gitignore` containing `*`, so nothing in it reaches `git status`.
- `giraffe prepare` builds or refreshes the index ahead of time, so the first search is not the one that pays for it.
- `--query` and `--page` go before `find`. Everything after `find` is a search word, never an option.

`giraffe --help` has the rest.

## Usage log

During this early stage giraffe writes a usage log, by default, to `~/.config/giraffe/log/` (`$XDG_CONFIG_HOME/giraffe/log/` if that variable is set): one file per day, one JSON line per record, a start record and an end record for each invocation. It records the command and its arguments (your search words), the repository root, how long it took, how many results it returned, the agent's session identifier from the environment, and how a failed command failed. A record is about 220 bytes. **The log stays on your machine; giraffe sends it nowhere.** It never changes what giraffe prints and a failure to write it never fails a command.

To turn it off, put this line in `~/.config/giraffe/config`:

    log = off

## License

This project is licensed under the **MIT License** — see [LICENSE](LICENSE) for the full text.

giraffe also carries code from other projects, under their own licences: [THIRD_PARTY.md](THIRD_PARTY.md) lists each one, with the Go modules giraffe depends on.
