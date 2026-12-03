package projects

import (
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

// mainWorktree resolves the .git file of a linked worktree or submodule at dir.
// A linked worktree's git directory names the common git directory in its
// commondir file; the main worktree is that directory's parent. Anything else
// is its own root.
func mainWorktree(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, ".git")) //nolint:gosec // G304: reads the .git marker of the folder being inspected
	if err != nil {
		return dir
	}
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return dir
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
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
