# giraffe

## What giraffe is

giraffe is a code search tool for coding agents. In a large codebase it points an agent at the files and declarations it needs, so the agent spends fewer tokens and fewer round trips finding them. It is a search, not a duplicate checker: the agent asks `giraffe find <words>` and gets back matching declarations and files with exact line ranges, and a function's call sites.

## Status

Implemented:

- `giraffe find <words>` over declaration names, doc comments, paths and call sites, tests included. A word that no name, doc comment or path contains is looked up in the text of the files, and the answer says where it is, or that it is nowhere.
- `--query` to narrow a search by attribute (`path:`, `project:`, `callers:`, `calls:` and others that result lines print), `--page` for the next page, and `--stdin` to read search words from standard input as well.
- `giraffe prepare` to build or refresh the index; a search builds or refreshes it by itself when needed. A refresh re-reads only what changed.
- `giraffe map`, a short map of the repository.
- `giraffe dump`, every declaration, call, use and implementation of the work tree or of a git revision, written to a tab-separated file.
- Repositories made of several Go modules, and extra roots listed in `.giraffe/roots`.
- `giraffe install`, `giraffe update` and `giraffe uninstall`, which put giraffe's two skills where coding agents read them and take them out again; a session-start hook, an MCP server and a plugin only when you name them as experiments.
- `giraffe mcp`, an MCP server whose one tool is `giraffe find`.
- A local usage log (off with one setting).

**Go, TypeScript, Scala and Codebook are the languages with a declaration extractor.** Go is read with Go's own `go/parser`; TypeScript (`.ts`, `.mts`, `.cts`, `.d.ts` and `.tsx`) and Scala (`.scala` and `.sc`) are read with tree-sitter; Codebook (`.cb`) is read with a parser that ANTLR generates from Codebook's grammar. Files in any other language are indexed as files only: a search can find them by path and by the text in them, but giraffe does not read their declarations.

`giraffe --help` lists the commands:

      giraffe find <word>...  entries whose name, doc or path has <word>,
        closest first; several: two or more first
      giraffe --query 'attr:value ...' find <word>...  the same, narrowed
      giraffe --query 'attr:value ...' find  browse a place, in file order
      giraffe --page N find <word>...  the next page
      giraffe --stdin find  words from stdin too
      giraffe prepare  build or refresh the index
      giraffe map  a map of this repository
      giraffe dump  all facts to a file; dump --help
      giraffe install | update | uninstall  the skills; install --help
      giraffe mcp  find as an MCP server, on stdio
      giraffe --help  this text

## Install

    go install github.com/sopranoworks/giraffe/cmd/giraffe@latest

This needs a Go toolchain and a C compiler: giraffe reads TypeScript and Scala with tree-sitter, which cgo compiles from C. The binary lands in `$(go env GOPATH)/bin`, which should be on your `PATH`.

- **Linux:** gcc or clang on the `PATH` (on Debian and Ubuntu, `sudo apt install build-essential`). cgo is on by default when a compiler is found; if `CGO_ENABLED=0` is set in your environment, unset it.
- **macOS:** the Xcode Command Line Tools (`xcode-select --install`), which provide clang.

## Install the skill

Agents learn about giraffe from its skills, so the skills have to be installed. They are built into the `giraffe` binary. The first is called `find-code`: in Claude Code, invoking it with the words to find — `/find-code <words>`, or the agent's own Skill call — runs `giraffe find` on them and hands back the answer with the skill's guidance in the same step. Codex shows the guidance; the agent then runs `giraffe find` itself. The second is called `list-declarations`: it tells the agent when to run `giraffe dump` and how to read and compare its file.

    giraffe install                      every agent below, global; lists what it will write and asks y/n
    giraffe install --agent claude       one agent
    giraffe install --local              for this repository only (the repository root, from git)
    giraffe install --global             for every repository (the default)
    giraffe install --path <dir>         write <dir>/SKILL.md, for an agent not listed
    giraffe update                       refresh what giraffe installed, wherever it installed it
    giraffe uninstall                    take out what giraffe installed
    giraffe install --help               the options, and the experimental ones

`giraffe install` writes the two skills, records them, and writes and asks about nothing else. With no `--agent` and no `--path`, it writes for every agent, after listing what it will write and asking y/n. If a skill is already at a destination, giraffe shows it and asks before overwriting. `--global` and `--local` conflict with each other, and neither goes with `--path`; `--path` does not go with `--agent`.

Built-in agents, and where the `find-code` skill goes (the file is always `SKILL.md` in a directory called `find-code`):

| `--agent` | `--global` (default) | `--local` |
|---|---|---|
| `claude` | `~/.claude/skills/find-code/SKILL.md` | `<repository root>/.claude/skills/find-code/SKILL.md` |
| `codex` | `~/.agents/skills/find-code/SKILL.md` | `<repository root>/.agents/skills/find-code/SKILL.md` |

Codex's destinations are from its documentation of skills (<https://learn.chatgpt.com/docs/build-skills>, formerly <https://developers.openai.com/codex/skills>): `$HOME/.agents/skills` for a user, `$REPO_ROOT/.agents/skills` for a repository.

The `list-declarations` skill is written beside `find-code`, in a directory of its own under the same parent: `~/.claude/skills/list-declarations/SKILL.md` beside `~/.claude/skills/find-code/SKILL.md`, and so on for each row. It is written wherever `find-code` is written into an agent's skills directory. With `--path` it is written only when the directory given is itself called `find-code` (or `giraffe`, the skill's earlier name), beside it in the same way; another `--path` gets `SKILL.md` alone. It is an entry of its own in the install list: `giraffe update` rewrites it and `giraffe uninstall` removes it.

giraffe keeps a list of what it installed, with a content hash of each file, in `~/.config/giraffe/installs.json`. `giraffe update` drops entries whose file is gone (a deleted skill is never recreated), lists what it will rewrite and the files you changed by hand separately, and asks once. It rewrites only what the list records: a giraffe skill in an agent's destinations that is not on the list is named and left as it is (`giraffe install` records it). The skill was called `giraffe`, in a directory of that name, before it was `find-code`: for such a skill on the list at a built-in agent's destination, `giraffe update` writes the `find-code` skill beside it and removes the old one (`giraffe install` writes the new name only, and says the old one is still there). A destination you configured keeps its path. `giraffe`, `giraffe --help` and `giraffe prepare` say in one line when an installed skill is out of date.

giraffe never writes `AGENTS.md`, `CLAUDE.md` or any other instruction file of yours.

### Experimental (not shown to be used)

`giraffe install` writes three more things only when you name them with `--experimental`, comma-separated for several. None of them has been shown to be used by an agent: they are experiments, and install says so, in one line, for each one it writes.

    giraffe install --experimental hook          the session-start hook
    giraffe install --experimental mcp           the MCP server
    giraffe install --experimental dp            the /dp:go plugin
    giraffe install --experimental hook,mcp,dp   all three

There is no other way to get them, and no name for all of them at once; an unknown name is an error that lists the known ones.

- **`hook`: a session-start hook** that runs `giraffe map` when a session starts, is resumed or cleared, and after the conversation is compacted, so the map reaches the agent's context. It is added under `"hooks"."SessionStart"` in `~/.claude/settings.json` for Claude Code and `~/.codex/hooks.json` for Codex; with `--local`, in `<repository root>/.claude/settings.json` and `<repository root>/.codex/hooks.json`. Codex runs it only once you have reviewed and trusted it (`/hooks` in Codex). An agent you configured yourself gets no hook, and `--path` none.
- **`mcp`: the MCP server** `giraffe`, for Claude Code at the global scope: `giraffe mcp`, whose one tool, `find`, is `giraffe find`. Its key is `"giraffe"` under `"mcpServers"` in `~/.claude.json`.
- **`dp`: the `/dp:go` plugin** (`dp@giraffe`), for Claude Code at the global scope. `/dp:go <task>` is a skill you type: it runs `giraffe find` on the words of the task, then has the agent find the existing code to follow, check that what it would add is not already there, list who depends on what it changes, and end with a short report of what it followed and reused. It takes `find-code`'s place for Claude Code: `~/.claude/skills/find-code/SKILL.md` is not written, and a `find-code` skill giraffe wrote there earlier is removed; `list-declarations` is written and recorded all the same. The plugin lives in a marketplace of giraffe's own and is installed and enabled the way Claude Code records an install of its own:

| What | Where |
|---|---|
| giraffe's marketplace | `~/.claude/plugins/marketplaces/giraffe/` |
| the installed copy Claude Code loads | `~/.claude/plugins/cache/giraffe/dp/<version>/` |
| the marketplace's key, `"giraffe"` | `~/.claude/plugins/known_marketplaces.json` |
| the plugin's key, `dp@giraffe` | `~/.claude/plugins/installed_plugins.json`, and `"enabledPlugins"` in `~/.claude/settings.json` |

`mcp` and `dp` are for Claude Code at the global scope only: with `--local`, `--path` or `--agent codex`, install says it did not write them and why. Nothing is asked about any of them: naming one is the asking. Before writing, install shows what it will add; in your files it sets its one key or entry and changes nothing else.

Each is recorded in the install list as experimental. `giraffe update` rewrites one when what this giraffe would write differs from what is there, keeps it experimental, and drops its entry when you took it out yourself.

`giraffe uninstall` takes out what the install list records, and nothing else: the skills giraffe wrote (a skill you changed by hand is kept), the hook, the MCP server and the plugin, and whatever an earlier giraffe wrote and recorded. In the JSON files it removes giraffe's own key or hook and leaves every other one. Then the entries go from the list.

### Other agents

Add an agent in `~/.config/giraffe/agents` (`$XDG_CONFIG_HOME/giraffe/agents` if that variable is set). One agent per line: a name, the directory that receives `SKILL.md` for a global install, and the same for a local install, relative to the repository root. Put a path with spaces in double quotes; `#` starts a comment.

    # name     global                        local
    myagent    ~/.myagent/skills/find-code   .myagent/skills/find-code

Then `giraffe install --agent myagent` works, and `giraffe install` with no options includes it. A configured agent named `claude` or `codex` replaces that built-in's destinations, and keeps its hook file for `--experimental hook`.

## Use

The agent runs `giraffe find <words>`; you rarely type it yourself.

    giraffe find station tallies crate count
    giraffe --query 'path:internal/ project:station' find Totalize
    giraffe --page 2 find station tallies crate count

- The first search builds the index. It creates a `.giraffe/` working directory at the repository root, and that directory ignores itself: giraffe writes `.giraffe/.gitignore` containing `*`, so nothing in it reaches `git status`.
- `giraffe prepare` builds or refreshes the index ahead of time, so the first search is not the one that pays for it.
- `--query`, `--page` and `--stdin` go before `find`. Everything after `find` is a search word, never an option.

`giraffe --help` has the rest.

### The map

`giraffe map` prints a short map of the repository the current directory is in: what it is made of, and the declarations the most other files call, cut to a budget, ending with how to find more. With `--experimental hook`, a session-start hook runs it. It never holds up or fails a session: outside a git repository, or when the index is not ready within 5 seconds, it prints nothing and exits 0. When it ran out of time, a detached `giraffe prepare` finishes the index, so the next session gets its map. The budget is 6000 bytes; `map_bytes = N` in `~/.config/giraffe/config` changes it, between 1000 and 9500.

### Every declaration at once: dump

`giraffe dump` writes everything giraffe knows about the repository's tree to a file: the parse as a ctags-like list, one fact per line, tab-separated, to grep, cut, join or diff. Declarations come only from Go, TypeScript, Scala and Codebook files; every other file of the tree is still a `file` line, its `read` column saying why it was not parsed.

    giraffe dump                      the work tree, as giraffe find sees it
    giraffe dump --rev <revision>     a tag, branch or commit, read from git's objects; nothing is checked out
    giraffe dump -o <file>            write elsewhere
    giraffe dump --lang L --path P --kind K    only the lines of that language, under that path, of that kind

The file is `.giraffe/dump.tsv`, or `.giraffe/dump-<commit>.tsv` with `--rev` (12 hex digits). giraffe prints the file's path alone to standard output, so `f=$(giraffe dump)` is the file. To standard error it prints one tab-separated line: the file's line count, the time taken, the files not parsed by extension, and how many were excluded.

The first line names the 24 columns: `fact` (`file`, `decl`, `impl`, `call` or `use`), `path`, `line`, `end`, `lang`, `kind`, `owner`, `name`, `access`, `exported`, `params`, `signature`, `via`, `test`, `project`, `position`, `size`, `decls`, `text`, `doc`, `read`, `typed`, `body` and `blob`. `giraffe dump --help` says what each holds. Two dumps of the same tree are byte-identical.

The same declarations at two revisions, without line numbers so that code that only moved does not show:

    a=$(giraffe dump --rev <older revision>)
    b=$(giraffe dump)
    for f in "$a" "$b"; do grep '^decl' "$f" | cut -f2,6-12,22,23 | sort > "$f.decl"; done
    diff "$a.decl" "$b.decl"

### The MCP server

`giraffe mcp` is an MCP server over standard input and output with one tool, `find`. Each call runs `giraffe find` with the words, and the optional query and page, given, and returns its answer. It takes no arguments and is started by the agent, not typed; `giraffe install --experimental mcp` registers it for Claude Code.

## Usage log

During this early stage giraffe writes a usage log, by default, to `~/.config/giraffe/log/` (`$XDG_CONFIG_HOME/giraffe/log/` if that variable is set): one file per day, one JSON line per record, a start record and an end record for each invocation. It records the command and its arguments (your search words), the repository root, how long it took, how many results it returned, the agent's session identifier from the environment, and how a failed command failed. A record is about 220 bytes. **The log stays on your machine; giraffe sends it nowhere.** It never changes what giraffe prints and a failure to write it never fails a command.

To turn it off, put this line in `~/.config/giraffe/config`:

    log = off

## License

This project is licensed under the **MIT License** — see [LICENSE](LICENSE) for the full text.

giraffe also carries code from other projects, under their own licences: [THIRD_PARTY.md](THIRD_PARTY.md) lists each one, with the Go modules giraffe depends on.
