package scanner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// A submodule is what .gitmodules declares. Any other directory in a
// repository that holds a .git is another repository — a linked
// worktree of that one included, whose content is the same project
// again — and nothing in it is indexed.

// DeclaredSubmodules names the submodules that the .gitmodules of the
// repository at rel under root declares, relative to root. With no
// such file, or one git cannot read, none is declared.
func DeclaredSubmodules(ctx context.Context, root, rel string) ([]string, error) {
	dir, err := filepath.Abs(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err != nil {
		return nil, nil
	}
	out, err := gitOutput(ctx, dir, nil, "config", "-z", "--file", ".gitmodules", "--get-regexp", `^submodule\..*\.path$`)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) || errors.Is(err, exec.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var declared []string
	for _, setting := range splitNUL(out) {
		if _, p, ok := strings.Cut(setting, "\n"); ok {
			declared = append(declared, path.Join(rel, p))
		}
	}
	return declared, nil
}
