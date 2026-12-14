package scanner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sopranoworks/giraffe/internal/crash"
)

// GitAnswer is what git said it ignores in one repository, kept with
// what the answer rests on, so that git is asked again only when that
// has changed. It rests on the files in Watched — the configuration,
// the exclude files, the index — and on the repository's working tree:
// the names in each directory the walk reads, its .gitignore files
// (both recorded in WalkDirEntry) and the repositories nested in it
// (Nested). What lies inside a directory git ignores by name cannot
// change the answer: nothing there can be re-included.
type GitAnswer struct {
	Stamp   string   // the state of Watched, and of the variables that move it
	Watched []string // absolute paths, present or not
	Nested  []string // nested repository roots found beneath, scan-root-relative
	// Ignored is relative to the repository: files by their path,
	// directories git ignores by name with a trailing "/". A directory
	// only all of whose contents happen to be ignored is not here — the
	// walk reads it, and sees what is added to it — its contents are.
	Ignored []string
}

// askGit asks git what it ignores in the repository rooted at dir.
// Asking, rather than reading ignore files here, takes in every source
// git itself reads — each .gitignore, the repository's info/exclude and
// core.excludesFile — with git's own precedence, configuration includes
// and case folding.
func askGit(ctx context.Context, dir string) (GitAnswer, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return GitAnswer{}, err
	}
	watched, err := ignoreSources(ctx, abs)
	if err != nil {
		return GitAnswer{}, err
	}
	// Taken before git is asked: a source that changes meanwhile leaves
	// a stamp that no longer matches.
	answer := GitAnswer{Stamp: stampOf(watched), Watched: watched}

	// With --directory, a directory holding nothing git would keep is
	// named itself; tracked files are never listed.
	listed, err := gitOutput(ctx, abs, nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return GitAnswer{}, err
	}
	var dirs []string
	for _, p := range splitNUL(listed) {
		if d, ok := strings.CutSuffix(p, "/"); ok {
			dirs = append(dirs, d)
		} else {
			answer.Ignored = append(answer.Ignored, p)
		}
	}
	// Which of those directories is ignored by name. Asked without the
	// trailing "/", with which a pattern for a directory's contents
	// matches the directory too.
	byName, err := checkIgnore(ctx, abs, dirs)
	if err != nil {
		return GitAnswer{}, err
	}
	for _, d := range byName {
		answer.Ignored = append(answer.Ignored, d+"/")
	}
	slices.Sort(answer.Ignored)
	return answer, nil
}

func checkIgnore(ctx context.Context, dir string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	// "./" keeps a name that begins with ":" from being read as
	// pathspec magic.
	var in bytes.Buffer
	for _, p := range paths {
		in.WriteString("./" + p + "\x00")
	}
	out, err := gitOutput(ctx, dir, &in, "check-ignore", "-z", "--stdin")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // none of them
	}
	if err != nil {
		return nil, err
	}
	var ignored []string
	for _, p := range splitNUL(out) {
		ignored = append(ignored, strings.TrimPrefix(p, "./"))
	}
	return ignored, nil
}

// ignoreSources names every file whose content can move git's answer
// for the repository at dir, apart from those of the working tree:
// where one is not there, its appearing counts.
func ignoreSources(ctx context.Context, dir string) ([]string, error) {
	gitDir, commonDir, err := gitDirs(dir)
	if err != nil {
		return nil, err
	}
	home := os.Getenv("HOME")
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	paths := []string{
		filepath.Join(dir, ".git"),
		filepath.Join(gitDir, "index"),
		filepath.Join(gitDir, "HEAD"),
		filepath.Join(gitDir, "config.worktree"),
		filepath.Join(commonDir, "config"),
		filepath.Join(commonDir, "info", "exclude"),
		filepath.Join(home, ".gitconfig"),
		filepath.Join(xdg, "git", "config"),
		filepath.Join(xdg, "git", "ignore"),
	}
	add := func(p, base string) {
		if p == "" {
			return
		}
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			p = filepath.Join(home, rest)
		} else if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		paths = append(paths, p)
	}
	for _, name := range []string{"GIT_INDEX_FILE", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"} {
		add(os.Getenv(name), dir)
	}
	// Where git's own build puts the system file, asked while the
	// configuration is read.
	system := make(chan string, 1)
	go func() {
		defer crash.Handle()
		out, err := gitOutput(ctx, dir, nil, "var", "GIT_CONFIG_SYSTEM")
		if err != nil {
			system <- "/etc/gitconfig" // a git too old to say
			return
		}
		system <- strings.TrimRight(string(out), "\n")
	}()

	// Every file that contributed a setting, and every file one of
	// them includes, there or not.
	out, err := gitOutput(ctx, dir, nil, "config", "-z", "--list", "--show-origin")
	if err != nil {
		return nil, err
	}
	fields := splitNUL(out)
	excludes := "" // core.excludesfile: the last setting of it wins
	for i := 0; i+1 < len(fields); i += 2 {
		file, ok := strings.CutPrefix(fields[i], "file:")
		if !ok {
			continue
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, file)
		}
		paths = append(paths, file)
		key, value, _ := strings.Cut(fields[i+1], "\n")
		if key == "core.excludesfile" {
			excludes = value
		}
		if key == "include.path" || (strings.HasPrefix(key, "includeif.") && strings.HasSuffix(key, ".path")) {
			add(value, filepath.Dir(file))
		}
	}

	// "~user" and "%(prefix)/" are git's to expand.
	if strings.HasPrefix(excludes, "%") || (strings.HasPrefix(excludes, "~") && !strings.HasPrefix(excludes, "~/")) {
		out, err := gitOutput(ctx, dir, nil, "config", "-z", "--type=path", "--get", "core.excludesfile")
		if err != nil {
			return nil, err
		}
		excludes = strings.TrimRight(string(out), "\x00")
	}
	add(excludes, dir)
	add(<-system, dir)

	slices.Sort(paths)
	return slices.Compact(paths), nil
}

// gitDirs is the repository directory of the checkout at dir, and the
// one it shares with the other worktrees of the same repository.
func gitDirs(dir string) (gitDir, commonDir string, err error) {
	gitDir = filepath.Join(dir, ".git")
	info, err := os.Stat(gitDir)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() { // a linked worktree or a submodule
		data, err := os.ReadFile(gitDir)
		if err != nil {
			return "", "", err
		}
		target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
		if !ok {
			return "", "", fmt.Errorf("%s names no repository", gitDir)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		gitDir = target
	}
	commonDir = gitDir
	if data, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		commonDir = strings.TrimSpace(string(data))
		if !filepath.IsAbs(commonDir) {
			commonDir = filepath.Join(gitDir, commonDir)
		}
	}
	return gitDir, commonDir, nil
}

// stampOf is the state of the watched files and of the environment
// variables that decide which files git reads.
func stampOf(watched []string) string {
	h := sha256.New()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE"} {
		fmt.Fprintf(h, "%s=%q\n", name, os.Getenv(name))
	}
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return !strings.HasPrefix(v, "GIT_CONFIG") })
	slices.Sort(env)
	fmt.Fprintf(h, "%q\n", env)
	for _, p := range watched {
		fmt.Fprintf(h, "%q %s\n", p, fileStamp(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fileStamp is a file's state by stat: "-" when it cannot be had.
func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d %d %v", info.ModTime().UnixNano(), info.Size(), info.Mode())
}

// gitOutput runs git in dir. git is kept from looking above dir for a
// repository: a .git there that git cannot use is an error, not the
// enclosing repository's answer applied to a directory it was not asked
// about.
func gitOutput(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	cmd.Stdin = stdin
	return cmd.Output()
}

func splitNUL(out []byte) []string {
	var fields []string
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			fields = append(fields, string(f))
		}
	}
	return fields
}
