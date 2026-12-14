package scanner

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
)

// gitIgnored asks git what it ignores in the repository rooted at dir,
// relative to dir: files by their path, directories with a trailing
// "/". Asking, rather than reading ignore files here, takes in every
// source git itself reads — each .gitignore, the repository's
// info/exclude and core.excludesFile — with git's own precedence,
// configuration includes and case folding. With --directory, a
// directory holding nothing git would keep is named itself, so the walk
// can leave the whole tree unopened; tracked files are never listed.
//
// git is kept from looking above dir for a repository: a .git there
// that git cannot use is an error, not the enclosing repository's
// answer applied to a directory it was not asked about.
func gitIgnored(ctx context.Context, dir string) (map[string]bool, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	cmd.Dir = abs
	cmd.Env = append(cmd.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(abs))
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	ignored := make(map[string]bool)
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			ignored[string(p)] = true
		}
	}
	return ignored, nil
}
