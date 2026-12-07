#!/bin/sh
# regenerate.sh — regenerate giraffe's TypeScript grammar from its three
# layers (README.md):
#
#   layer 1  package.json / package-lock.json: tree-sitter-typescript and
#            tree-sitter-javascript as published, and the tree-sitter CLI
#   layer 2  patches/: one patch per change, applied in name order
#   layer 3  derived/: the override grammar.js (giraffe's cut)
#
# and install the derived grammar's generated C into ../tsgrammar, where
# cgo compiles it, and the full grammar's into ../tsfull (not committed;
# built only with -tags giraffe_full, for the equivalence test).
#
#   ./regenerate.sh           regenerate and install
#   ./regenerate.sh --check   regenerate and compare with what is
#                             installed; exit 1 on any difference
#
# Needs: go (to run npmgo), curl, gunzip, git (for `git apply`), a POSIX
# shell. No Node: the CLI evaluates grammar.js with its built-in
# JavaScript runtime (--js-runtime native). Work files go to
# $GIRAFFE_GRAMMAR_WORK, default ./build (ignored by git).
set -eu

here=$(cd "$(dirname "$0")" && pwd)
work=${GIRAFFE_GRAMMAR_WORK:-$here/build}
check=false
[ "${1:-}" = --check ] && check=true
npmgo_version=v0.4.1

mkdir -p "$work"

# layer 1: the pinned packages, from the lock file
go run "github.com/sopranoworks/npmgo/cmd/npmgo@$npmgo_version" install \
	--lockfile "$here/package-lock.json" --target "$work/node_modules" --cache-dir "$work/npmgo-cache" >/dev/null

# the CLI binary the pinned tree-sitter-cli package would download
cli_version=$(sed -n 's/^ *"version": "\(.*\)",$/\1/p' "$work/node_modules/tree-sitter-cli/package.json")
case "$(uname -s)-$(uname -m)" in
Linux-x86_64) asset=tree-sitter-linux-x64.gz ;;
Linux-aarch64 | Linux-arm64) asset=tree-sitter-linux-arm64.gz ;;
Darwin-arm64) asset=tree-sitter-macos-arm64.gz ;;
Darwin-x86_64) asset=tree-sitter-macos-x64.gz ;;
*) echo "regenerate.sh: no tree-sitter CLI release for $(uname -s) $(uname -m)" >&2; exit 2 ;;
esac
cli=$work/cli/tree-sitter-$cli_version
if [ ! -x "$cli" ]; then
	mkdir -p "$work/cli"
	curl -fsSL -o "$work/cli/$asset" "https://github.com/tree-sitter/tree-sitter/releases/download/v$cli_version/$asset"
	want=$(grep " $asset\$" "$here/tree-sitter-cli.sha256" | cut -d' ' -f1)
	got=$( (sha256sum "$work/cli/$asset" 2>/dev/null || shasum -a 256 "$work/cli/$asset") | cut -d' ' -f1)
	if [ -z "$want" ] || [ "$want" != "$got" ]; then
		echo "regenerate.sh: $asset sha256 $got, want $want" >&2
		exit 2
	fi
	gunzip -c "$work/cli/$asset" >"$cli.tmp" && chmod +x "$cli.tmp" && mv "$cli.tmp" "$cli"
fi

# layer 2: a fresh copy of the upstream sources, patched
rm -rf "$work/src" "$work/derived" "$work/out"
mkdir -p "$work/src"
cp -R "$work/node_modules/tree-sitter-javascript" "$work/node_modules/tree-sitter-typescript" "$work/src/"
for p in "$here"/patches/javascript/*.patch; do (cd "$work/src/tree-sitter-javascript" && git apply "$p"); done
for p in "$here"/patches/typescript/*.patch; do (cd "$work/src/tree-sitter-typescript" && git apply "$p"); done
# The built-in runtime does not resolve package names; point the one
# require of another package at its path. No syntax changes.
sed "s#require('tree-sitter-javascript/grammar')#require('../../tree-sitter-javascript/grammar.js')#" \
	"$work/src/tree-sitter-typescript/common/define-grammar.js" >"$work/define-grammar.js"
mv "$work/define-grammar.js" "$work/src/tree-sitter-typescript/common/define-grammar.js"

# layer 3
cp -R "$here/derived" "$work/derived"

generate() { # generate GRAMMAR_DIR OUT_DIR
	(cd "$1" && "$cli" generate --js-runtime native -o "$2" >/dev/null)
}
for d in typescript tsx; do
	generate "$work/src/tree-sitter-typescript/$d" "$work/out/full/$d"
	generate "$work/derived/$d" "$work/out/derived/$d"
done

# what cgo compiles, one directory per grammar: each dialect's parser,
# upstream's scanner (common/scanner.h with layer 2) behind the
# dialect's scanner functions, and the one header they include, kept
# beside them so Go's build cache sees every file it compiles.
assemble() { # assemble OUT_SUBDIR DEST PREFIX BUILD_LINE
	src=$work/out/$1 dest=$2 prefix=$3 line=$4
	mkdir -p "$dest"
	for d in typescript tsx; do
		{ [ -n "$line" ] && printf '%s\n\n' "$line"
		  sed 's#^\#include "tree_sitter/parser.h"#\#include "parser.h"#' "$src/$d/parser.c"; } >"$dest/parser_$d.c"
		{ [ -n "$line" ] && printf '%s\n\n' "$line"
		  sed -e 's#^\#include "../../common/scanner.h"#\#include "scanner.h"#' \
			-e "s#tree_sitter_${d}_external#tree_sitter_${prefix}${d}_external#g" \
			"$work/src/tree-sitter-typescript/$d/src/scanner.c"; } >"$dest/scanner_$d.c"
	done
	sed 's#^\#include "tree_sitter/parser.h"#\#include "parser.h"#' \
		"$work/src/tree-sitter-typescript/common/scanner.h" >"$dest/scanner.h"
	cp "$src/typescript/tree_sitter/parser.h" "$dest/parser.h"
	# upstream's notices, for the code these files are generated from or copied out of
	cp "$work/node_modules/tree-sitter-typescript/LICENSE" "$dest/LICENSE-tree-sitter-typescript"
	cp "$work/node_modules/tree-sitter-javascript/LICENSE" "$dest/LICENSE-tree-sitter-javascript"
	cp "$work/node_modules/tree-sitter-cli/LICENSE" "$dest/LICENSE-tree-sitter"
}
assemble derived "$work/out/tsgrammar" giraffe_ ""
assemble full "$work/out/tsfull" "" "//go:build giraffe_full"
(cd "$work/out/tsgrammar" && for f in *.c *.h LICENSE-*; do
	(sha256sum "$f" 2>/dev/null || shasum -a 256 "$f")
done) >"$work/out/generated.sha256"

files="parser_typescript.c parser_tsx.c scanner_typescript.c scanner_tsx.c scanner.h parser.h LICENSE-tree-sitter-typescript LICENSE-tree-sitter-javascript LICENSE-tree-sitter"
if $check; then
	status=0
	for f in $files; do
		cmp -s "$work/out/tsgrammar/$f" "$here/../tsgrammar/$f" || { echo "differs: tsgrammar/$f"; status=1; }
	done
	cmp -s "$work/out/generated.sha256" "$here/generated.sha256" || { echo "differs: grammar/generated.sha256"; status=1; }
	[ $status = 0 ] && echo "regenerate.sh: the committed grammar is what the three layers produce"
	exit $status
fi
for f in $files; do
	cp "$work/out/tsgrammar/$f" "$here/../tsgrammar/$f"
	cp "$work/out/tsfull/$f" "$here/../tsfull/$f"
done
cp "$work/out/generated.sha256" "$here/generated.sha256"
echo "regenerate.sh: installed tsgrammar (and tsfull, not committed)"
