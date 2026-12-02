package cli

import (
	"blueline/internal/implementation"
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
	if _, err := implementation.Mark(root, "Home.ble", doc.FindLocal("home"), []string{"app.go"}); err != nil {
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
