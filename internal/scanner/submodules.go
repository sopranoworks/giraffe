package scanner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// A submodule is what .gitmodules declares. Any other directory in a
// repository that holds a .git is another repository — a linked
// worktree of that one included, whose content is the same project
// again — and nothing in it is indexed.

// Declared is what one repository's .gitmodules declares, kept with the
// state of that file (see GitAnswer).
type Declared struct {
	Key   string
	Paths []string // scan-root-relative
}

// DeclaredSubmodules names the submodules that the .gitmodules of the
// repository at rel under root declares, relative to root. With no
// such file, or one git cannot read, none is declared.
func DeclaredSubmodules(ctx context.Context, root, rel string) ([]string, error) {
	dir := filepath.Join(root, rel)
	if gitmodulesKey(dir) == "" {
		return nil, nil
	}
	paths, _, err := askDeclared(ctx, dir, rel)
	return paths, err
}

// gitmodulesKey is the state of dir's .gitmodules by stat, "" when
// there is none to be had.
func gitmodulesKey(dir string) string {
	info, err := os.Stat(filepath.Join(dir, ".gitmodules"))
	if err != nil {
		return ""
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d %d %d %d", st.Dev, st.Ino, info.Size(), info.ModTime().UnixNano())
}

// declaredIn is DeclaredSubmodules for the walk: git is asked only when
// the file is not the one the kept answer was read from.
func (w *walker) declaredIn(rel, dir string) ([]string, error) {
	key := gitmodulesKey(dir)
	if key == "" {
		return nil, nil
	}
	if a, ok := w.prev.Modules[rel]; ok && a.Key == key {
		w.next.Modules[rel] = a
		return a.Paths, nil
	}
	paths, answered, err := askDeclared(w.ctx, dir, rel)
	if answered {
		w.next.Modules[rel] = Declared{Key: key, Paths: paths}
		w.asked = true
	}
	return paths, err
}

// askDeclared asks git. answered is false where it gave no verdict on
// the file, which is then not to be kept.
func askDeclared(ctx context.Context, dir, rel string) (declared []string, answered bool, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, false, err
	}
	out, err := gitOutput(ctx, dir, nil, "config", "-z", "--file", ".gitmodules", "--get-regexp", `^submodule\..*\.path$`)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, false, ctxErr
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil, exit.ExitCode() == 1, nil // 1: it declares none
	}
	if errors.Is(err, exec.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	for _, setting := range splitNUL(out) {
		if _, p, ok := strings.Cut(setting, "\n"); ok {
			declared = append(declared, path.Join(rel, p))
		}
	}
	return declared, true, nil
}
