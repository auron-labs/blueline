// Package gitrepo finds the git checkout that holds a folder and runs git in
// it. Finding reads git's own files instead of running git: the editor built
// for browsers cannot start programs, and the editor's project scan asks again
// whenever the project changes.
package gitrepo

import (
	"blueline/internal/hideconsole"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Repo is a git checkout.
type Repo struct {
	// WorkTree is the checkout's folder; for a linked worktree, its own.
	WorkTree string
	// Main is the main worktree's folder, which every linked worktree of the
	// repository shares. It is WorkTree for anything that is not a linked
	// worktree, a submodule among them.
	Main   string
	gitDir string
}

// Find is the checkout holding dir, or false outside one. As git does, it
// skips a .git folder that has no HEAD, such as one left empty. A folder this
// process may not read, as one outside the folders a browser tab is given,
// holds no checkout it can see.
func Find(dir string) (Repo, bool, error) {
	for {
		marker := filepath.Join(dir, ".git")
		fi, err := os.Stat(marker)
		switch {
		case err == nil && fi.IsDir() && hasHead(marker):
			return Repo{WorkTree: dir, Main: dir, gitDir: marker}, true, nil
		case err == nil && !fi.IsDir():
			return linked(dir)
		case err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission):
			return Repo{}, false, fmt.Errorf("find git repository: %w", err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return Repo{}, false, nil
		}
		dir = parent
	}
}

func hasHead(gitDir string) bool {
	_, err := os.Stat(filepath.Join(gitDir, "HEAD"))
	return err == nil
}

// linked is the checkout at dir whose .git file names its git directory: a
// linked worktree or a submodule. A linked worktree's git directory names the
// repository's common git directory in its commondir file, and the main
// worktree is that directory's parent.
func linked(dir string) (Repo, bool, error) {
	marker := filepath.Join(dir, ".git")
	data, err := os.ReadFile(marker) //nolint:gosec // G304: reads the .git marker of the folder being inspected
	if err != nil {
		return Repo{}, false, fmt.Errorf("read %s: %w", marker, err)
	}
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return Repo{}, false, fmt.Errorf("%s names no git directory", marker)
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	repo := Repo{WorkTree: dir, Main: dir, gitDir: gitDir}
	common, err := os.ReadFile(filepath.Join(gitDir, "commondir")) //nolint:gosec // G304: reads git's own commondir file inside the repository
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return repo, true, nil
	case err != nil:
		return Repo{}, false, fmt.Errorf("read the git directory of %s: %w", dir, err)
	}
	commonDir := strings.TrimSpace(string(common))
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(gitDir, commonDir)
	}
	if filepath.Base(commonDir) == ".git" {
		repo.Main = filepath.Dir(commonDir)
	}
	return repo, true, nil
}

// HeadPath is the file that names what the checkout has checked out.
func (r Repo) HeadPath() string { return filepath.Join(r.gitDir, "HEAD") }

// Branch is the branch checked out in the checkout holding dir, the short
// commit hash when HEAD is detached, or "" outside a checkout. A linked
// worktree answers with its own branch.
func Branch(dir string) (string, error) {
	repo, ok, err := Find(dir)
	if !ok {
		return "", noBranchWhenUnreadable(err)
	}
	head := repo.HeadPath()
	data, err := os.ReadFile(head) //nolint:gosec // G304: reads git's own HEAD file
	if err != nil {
		return "", noBranchWhenUnreadable(fmt.Errorf("git branch: %w", err))
	}
	name := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(name, "ref:"); ok {
		return strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/"), nil
	}
	if len(name) < shortHashLen {
		return "", fmt.Errorf("git branch: %s holds no commit or branch", head)
	}
	return name[:shortHashLen], nil
}

const shortHashLen = 7

// noBranchWhenUnreadable drops a permission error: a repository this process
// may not read has no branch to show, as one outside the folders a browser
// tab is given.
func noBranchWhenUnreadable(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

// runTimeout bounds a git command, so a git that hangs, such as on another
// process's lock, cannot hold up its caller for good.
const runTimeout = 30 * time.Second

// Run runs git with args in dir, feeding it stdin, and returns what it
// printed. The error carries what git printed to stderr.
func Run(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	return RunEnv(ctx, dir, nil, stdin, args...)
}

// RunEnv is Run with env, as "name=value", added to git's environment.
func RunEnv(ctx context.Context, dir string, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := hideconsole.CommandContext(ctx, "git", args...)
	var stderr bytes.Buffer
	cmd.Dir, cmd.Stdin, cmd.Stderr = dir, stdin, &stderr
	if len(env) > 0 {
		cmd.Env = append(cmd.Environ(), env...)
	}
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, msg)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}
