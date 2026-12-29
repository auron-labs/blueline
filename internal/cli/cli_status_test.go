package cli

import (
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"blueline/internal/implementation"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStatusCheckFailsOnlyWhenALinkIsNotInSync(t *testing.T) {
	root := t.TempDir()
	design := filepath.Join(root, ".blueline", "Home.ble")
	code := filepath.Join(root, "app.go")
	for path, content := range map[string]string{design: exportDoc, code: "one"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := implementation.SetEnabled(root, false); err != nil {
		t.Fatal(err)
	}
	status := func(args ...string) int { return Run(append([]string{"status", "--project", root}, args...)) }

	if code := status("--check"); code == 0 {
		t.Fatal("status of a project that does not track succeeded")
	}
	if err := implementation.SetEnabled(root, true); err != nil {
		t.Fatal(err)
	}
	if code := status("--check"); code != 0 {
		t.Fatalf("an unlinked screen failed --check: exit %d", code)
	}
	doc, err := implementation.LoadDesign(root, "Home.ble")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := implementation.Mark(root, root, "Home.ble", doc.FindLocal("home"), []string{"app.go"}); err != nil {
		t.Fatal(err)
	}
	if code := status("--check"); code != 0 {
		t.Fatalf("a link in sync failed --check: exit %d", code)
	}
	if err := os.WriteFile(code, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := status(); code != 0 {
		t.Errorf("without --check, status exit %d", code)
	}
	if code := status("--check", "--json"); code != 1 {
		t.Errorf("a changed link: --check exit %d, want 1", code)
	}
}

func TestStatusComparesTheCodeOfTheWorktreeItRunsIn(t *testing.T) {
	root := docpath.Canonical(t.TempDir())
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
		if _, err := gitrepo.Run(context.Background(), root, nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".blueline"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{".blueline/Home.ble": exportDoc, "app.go": "one"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := implementation.LoadDesign(root, "Home.ble")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := implementation.Mark(root, root, "Home.ble", doc.FindLocal("home"), []string{"app.go"}); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "x")
	linked := filepath.Join(root, "linked")
	git("worktree", "add", "-q", linked)
	if err := os.WriteFile(filepath.Join(linked, "app.go"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(linked)
	if code := Run([]string{"status", "--check"}); code != 1 {
		t.Errorf("changed code in the worktree: --check exit %d, want 1", code)
	}
	if code := Run([]string{"status", "--check", "--project", root}); code != 0 {
		t.Errorf("--project names the main worktree: --check exit %d, want 0", code)
	}
}
