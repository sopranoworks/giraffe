# Third-party code

giraffe itself is under the MIT License ([LICENSE](LICENSE)). It also carries
code from the projects below, all under the MIT License. Each project's
licence text is kept beside the code: in `internal/lang/typescript/tsgrammar/`
(`LICENSE-tree-sitter`, `LICENSE-tree-sitter-javascript`,
`LICENSE-tree-sitter-typescript`) and, with the same three files, in
`internal/lang/typescript/grammar/`.

## Copied into this repository

| component | version | where it is in the tree | licence | copyright |
|---|---|---|---|---|
| [tree-sitter](https://github.com/tree-sitter/tree-sitter) (the CLI that generates the parsers) | 0.27.0 | `internal/lang/typescript/tsgrammar/parser.h`, and the generated `parser_typescript.c` and `parser_tsx.c` | MIT | Copyright (c) 2018 Max Brunsfeld |
| [tree-sitter-javascript](https://github.com/tree-sitter/tree-sitter-javascript) | 0.25.0 | its grammar, through tree-sitter-typescript's, in the generated parsers of `internal/lang/typescript/tsgrammar/`; changed by `internal/lang/typescript/grammar/patches/javascript/` | MIT | Copyright (c) 2014 Max Brunsfeld |
| [tree-sitter-typescript](https://github.com/tree-sitter/tree-sitter-typescript) | 0.23.2 | its grammar in the generated parsers, and its external scanner as `scanner.h`, `scanner_typescript.c` and `scanner_tsx.c`, in `internal/lang/typescript/tsgrammar/`; changed by `internal/lang/typescript/grammar/patches/typescript/` | MIT | Copyright (c) 2017 Max Brunsfeld |

`internal/lang/typescript/grammar/derived/` is giraffe's own, written over the
grammars above through tree-sitter's grammar inheritance.

## The patches' sources

Each patch in `internal/lang/typescript/grammar/patches/` begins with its
source. The changes below come from forks of, and pull requests to, the
MIT-licensed projects above, and are under the same licence and copyright
line as the project they change. Authors are named as the patch headers
name them.

| patch | source | author |
|---|---|---|
| `javascript/01-reserved-words-after-optional-chaining.patch` | tree-sitter-javascript commit ef4f80b, merged into [SegaraRai/tree-sitter-javascript](https://github.com/SegaraRai/tree-sitter-javascript) at 8a2ec57 (upstream issue tree-sitter-javascript#377) | Bobby Bonestell |
| `javascript/02-jsx-keyword-names.patch` | SegaraRai/tree-sitter-javascript commit e6d6e42 | SegaraRai |
| `typescript/01-javascript-0.25.patch` | upstream pull request [tree-sitter-typescript#357](https://github.com/tree-sitter/tree-sitter-typescript/pull/357) (commits f219ddd, 2545b02), merged into [SegaraRai/tree-sitter-typescript](https://github.com/SegaraRai/tree-sitter-typescript) at e6e159a | Bobby Bonestell |
| `typescript/02-tsx-parsing.patch` | SegaraRai/tree-sitter-typescript commit 3107ef3 | SegaraRai |
| `typescript/03-export-type-star.patch` | commit 9cef013, in SegaraRai/tree-sitter-typescript | Mario Nebl |
| `typescript/04-variance-annotations.patch` | commit 47dfa9f, in SegaraRai/tree-sitter-typescript | Mario Nebl |
| `typescript/05-accessor-modifiers-import-types.patch` | commit 1b3e602, in SegaraRai/tree-sitter-typescript | Jan Erik Hanssen |
| `typescript/06-declaration-parsing.patch` | [BrokkAi/tree-sitter-typescript](https://github.com/BrokkAi/tree-sitter-typescript) commit 2e658ae, including upstream pull request [#365](https://github.com/tree-sitter/tree-sitter-typescript/pull/365) | David Baker Effendi; #365 by elecnix |
| `typescript/07-import-type-suffixes.patch` | BrokkAi/tree-sitter-typescript commit a2a2e57 | David Baker Effendi |
| `typescript/08-tsx-ampersands.patch` | BrokkAi/tree-sitter-typescript commit 6af1dee | Jonathan Ellis |
| `typescript/09-asi-before-lt-in-types.patch` | [marionebl/tree-sitter-typescript](https://github.com/marionebl/tree-sitter-typescript) commit 4cbff7a | Mario Nebl |
| `typescript/10-asi-before-in-names.patch` | marionebl/tree-sitter-typescript commit f7ad51e | Mario Nebl |
| `typescript/11-template-literal-type-escapes.patch` | marionebl/tree-sitter-typescript commit 53071c9 | Mario Nebl |
| `typescript/12-tuple-label-predefined-type.patch` | upstream pull request [tree-sitter-typescript#374](https://github.com/tree-sitter/tree-sitter-typescript/pull/374) (commit f7583fe) | Miloš Brajević |

Patches 13 to 18 of `typescript/` are giraffe's own.

## Dependencies

Go modules giraffe depends on. They are not copied into this repository;
`go` fetches them, each with its own licence.

| module | version | licence | copyright |
|---|---|---|---|
| github.com/antlr4-go/antlr/v4 | v4.13.1 | BSD-3-Clause | Copyright (c) 2012-2023 The ANTLR Project |
| github.com/mattn/go-pointer | v0.0.1 | MIT | Copyright (c) 2019 Yasuhiro Matsumoto |
| github.com/tree-sitter/go-tree-sitter | v0.25.0 | MIT | Copyright (c) 2024 Amaan Qureshi |
| github.com/tree-sitter/tree-sitter-scala | v0.26.14 | MIT | Copyright (c) 2018 Max Brunsfeld and GitHub |
| go.etcd.io/bbolt | v1.5.0 | MIT | Copyright (c) 2013 Ben Johnson |
| golang.org/x/exp | v0.0.0-20240506185415-9bf2ced13842 | BSD-3-Clause | Copyright (c) 2009 The Go Authors |
| golang.org/x/sys | v0.45.0 | BSD-3-Clause | Copyright 2009 The Go Authors |
