package projects

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitRoot(t *testing.T) {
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

	for name, c := range map[string]struct{ dir, want string }{
		"repository subfolder": {filepath.Join(main, "src", "ui"), main},
		"repository root":      {main, main},
		"linked worktree":      {filepath.Join(linked, "src"), main},
		"submodule":            {submodule, submodule},
		"outside git":          {base, ""},
	} {
		if got := GitRoot(c.dir); got != c.want {
			t.Errorf("%s: GitRoot(%s) = %q, want %q", name, c.dir, got, c.want)
		}
	}
}
