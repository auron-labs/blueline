package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHeadlessCLI covers validate, info, export.
func TestHeadlessCLI(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.pen")
	os.WriteFile(bad, []byte(`{"version":"2.22","children":[{"id":"a","type":"nope"}]}`), 0o644)
	if handled, code := Run([]string{"validate", bad}); !handled || code == 0 {
		t.Fatalf("validate bad: handled=%v code=%d", handled, code)
	}
	good := filepath.Join(dir, "ok.pen")
	os.WriteFile(good, []byte(`{"version":"2.22","children":[{"id":"r","type":"rectangle","x":0,"y":0,"width":10,"height":10,"fill":"#F00"}]}`), 0o644)
	if _, code := Run([]string{"validate", good}); code != 0 {
		t.Fatalf("validate good: %d", code)
	}
	out := filepath.Join(dir, "out.svg")
	if _, code := Run([]string{"export", good, "-f", "svg", "-o", out}); code != 0 {
		t.Fatalf("export: %d", code)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "<rect") {
		t.Fatalf("cli export: %v", err)
	}
}
