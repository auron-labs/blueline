package gitrepo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFind(t *testing.T) {
	base := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main := filepath.Join(base, "main")
	write(filepath.Join(main, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(filepath.Join(main, "src", "ui", "x.go"), "")

	linked := filepath.Join(base, "linked")
	write(filepath.Join(main, ".git", "worktrees", "linked", "commondir"), "../..\n")
	write(filepath.Join(linked, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "linked")+"\n")
	write(filepath.Join(linked, "src", "x.go"), "")

	submodule := filepath.Join(main, "vendor", "lib")
	write(filepath.Join(main, ".git", "modules", "lib", "HEAD"), "")
	write(filepath.Join(submodule, ".git"), "gitdir: ../../.git/modules/lib\n")

	inEmptyGitDir := filepath.Join(main, "scratch", "project")
	if err := os.MkdirAll(filepath.Join(main, "scratch", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct{ dir, workTree, main string }{
		"repository subfolder": {filepath.Join(main, "src", "ui"), main, main},
		"repository root":      {main, main, main},
		"linked worktree":      {filepath.Join(linked, "src"), linked, main},
		"submodule":            {submodule, submodule, submodule},
		"empty .git folder":    {inEmptyGitDir, main, main},
		"outside git":          {base, "", ""},
	} {
		repo, ok, err := Find(c.dir)
		if err != nil || ok != (c.workTree != "") || repo.WorkTree != c.workTree || repo.Main != c.main {
			t.Errorf("%s: Find(%s) = %+v, %v, %v; want work tree %q and main %q", name, c.dir, repo, ok, err, c.workTree, c.main)
		}
	}
}

func TestBranch(t *testing.T) {
	base := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main := filepath.Join(base, "main")
	write(filepath.Join(main, ".git", "HEAD"), "ref: refs/heads/feat/sidebar\n")
	write(filepath.Join(main, "src", "x.go"), "")

	linked := filepath.Join(base, "linked")
	gitDir := filepath.Join(main, ".git", "worktrees", "linked")
	write(filepath.Join(gitDir, "HEAD"), "ref: refs/heads/fix\n")
	write(filepath.Join(linked, ".git"), "gitdir: "+gitDir+"\n")

	detached := filepath.Join(base, "detached")
	write(filepath.Join(detached, ".git", "HEAD"), "315dacc1f0e2b7c4a9d8e6f5a4b3c2d1e0f9a8b7\n")

	inEmptyGitDir := filepath.Join(base, "scratch", "project")
	if err := os.MkdirAll(filepath.Join(base, "scratch", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(inEmptyGitDir, "x.go"), "")

	for name, c := range map[string]struct{ dir, want string }{
		"checkout subfolder": {filepath.Join(main, "src"), "feat/sidebar"},
		"empty .git folder":  {inEmptyGitDir, ""},
		"linked worktree":    {linked, "fix"},
		"detached HEAD":      {detached, "315dacc"},
		"outside git":        {base, ""},
	} {
		got, err := Branch(c.dir)
		if err != nil || got != c.want {
			t.Errorf("%s: Branch(%s) = %q, %v; want %q", name, c.dir, got, err, c.want)
		}
	}
}
