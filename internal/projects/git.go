package projects

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// GitRoot is the folder of the git repository holding dir, or "" outside one.
// A linked worktree resolves to the main worktree's folder, so every checkout
// of a repository shares one project.
func GitRoot(dir string) string {
	for {
		fi, err := os.Stat(filepath.Join(dir, ".git"))
		switch {
		case err == nil && fi.IsDir():
			return dir
		case err == nil:
			return mainWorktree(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// Branch is the branch checked out in the git checkout holding dir, the short
// commit hash when HEAD is detached, or "" outside a repository. A linked
// worktree answers with its own branch.
func Branch(dir string) (string, error) {
	name, err := searchBranch(dir)
	// A repository this process may not read has no branch to show, as one
	// outside the folders a browser tab is given.
	if errors.Is(err, fs.ErrPermission) {
		return "", nil
	}
	return name, err
}

func searchBranch(dir string) (string, error) {
	for {
		marker := filepath.Join(dir, ".git")
		fi, err := os.Stat(marker)
		if err == nil && fi.IsDir() && !hasHead(marker) {
			// Git itself skips a .git folder without a HEAD, such as one
			// left empty, and keeps looking further up.
			err = fs.ErrNotExist
		}
		if err == nil {
			gitDir := marker
			if !fi.IsDir() {
				if gitDir, err = linkedGitDir(dir); err != nil {
					return "", err
				}
			}
			return headName(gitDir)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("git branch: %w", err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

func hasHead(gitDir string) bool {
	_, err := os.Stat(filepath.Join(gitDir, "HEAD"))
	return err == nil
}

const shortHashLen = 7

func headName(gitDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(gitDir, "HEAD")) //nolint:gosec // G304: reads git's own HEAD file
	if err != nil {
		return "", fmt.Errorf("git branch: %w", err)
	}
	head := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(head, "ref:"); ok {
		return strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/"), nil
	}
	if len(head) < shortHashLen {
		return "", fmt.Errorf("git branch: %s holds no commit or branch", filepath.Join(gitDir, "HEAD"))
	}
	return head[:shortHashLen], nil
}

// linkedGitDir is the git directory that the .git file of a linked worktree or
// submodule at dir names.
func linkedGitDir(dir string) (string, error) {
	marker := filepath.Join(dir, ".git")
	data, err := os.ReadFile(marker) //nolint:gosec // G304: reads the .git marker of the folder being inspected
	if err != nil {
		return "", fmt.Errorf("read %s: %w", marker, err)
	}
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return "", fmt.Errorf("%s names no git directory", marker)
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	return gitDir, nil
}

// mainWorktree resolves the .git file of a linked worktree or submodule at dir.
// A linked worktree's git directory names the common git directory in its
// commondir file; the main worktree is that directory's parent. Anything else
// is its own root.
func mainWorktree(dir string) string {
	gitDir, err := linkedGitDir(dir)
	if err != nil {
		return dir
	}
	common, err := os.ReadFile(filepath.Join(gitDir, "commondir")) //nolint:gosec // G304: reads git's own commondir file inside the repository
	if err != nil {
		return dir
	}
	commonDir := strings.TrimSpace(string(common))
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(gitDir, commonDir)
	}
	if filepath.Base(commonDir) != ".git" {
		return dir
	}
	return filepath.Dir(commonDir)
}
