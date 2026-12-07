package scanner

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// StreamTree is StreamTracked for a git revision instead of the work
// tree: `git ls-tree -r` of rev under root, each blob
// path filtered and marked against scope the way StreamTracked filters
// the tracked half, with FileMeta.Size the blob's size. A submodule
// (a gitlink) and a symbolic link have no content of their own at rev
// and are skipped; their paths are still marker candidates.
func StreamTree(ctx context.Context, root, rev string, scope Scope, onMeta func(FileMeta), onMarker func(path string)) error {
	rules := baseRules(scope)
	markers := mergedMarkers(scope)
	return streamGitLines(ctx, root, func(line string) error {
		tab := strings.IndexByte(line, '\t')
		if tab < 0 {
			return fmt.Errorf("unexpected `git ls-tree` line: %q", line)
		}
		fields := strings.Fields(line[:tab])
		if len(fields) != 4 {
			return fmt.Errorf("unexpected `git ls-tree` line: %q", line)
		}
		mode, kind, hash, sizeField, relPath := fields[0], fields[1], fields[2], fields[3], line[tab+1:]
		if kind == "blob" && mode != symlinkMode && included(relPath, rules, false, nil) {
			size, _ := strconv.ParseInt(sizeField, 10, 64)
			onMeta(FileMeta{Path: relPath, BlobHash: hash, Size: size})
		}
		if isMarker(relPath, markers) {
			onMarker(relPath)
		}
		return nil
	}, "-c", "core.quotePath=false", "ls-tree", "-r", "-l", "--full-tree", rev)
}

// symlinkMode is a symbolic link's mode in a git tree.
const symlinkMode = "120000"
