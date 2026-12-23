package cli

import (
	"blueline/internal/cliexit"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepairCommand(t *testing.T) {
	dir := t.TempDir()
	bad := `{"version":"1","children":[{"id":"t","type":"text","content":"Edit "coder""}]}`
	good := `{"version":"1","children":[]}`
	for name, src := range map[string]string{"bad.ble": bad, "good.ble": good, "trunc.ble": `{"version":"1",`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}

	stdout, _, code := runCLI(t, "", "repair", dir, "--dry-run")
	if code != cliexit.Failed || !strings.Contains(stdout, "quotes escaped: 2") || !strings.Contains(stdout, "good.ble: valid, skipped") || read("bad.ble") != bad {
		t.Fatalf("dry run: code %d, stdout %s, bad.ble %s", code, stdout, read("bad.ble"))
	}
	stdout, _, code = runCLI(t, "", "repair", filepath.Join(dir, "bad.ble"))
	if code != 0 || !strings.Contains(stdout, "original saved as") {
		t.Fatalf("repair: code %d, stdout %s", code, stdout)
	}
	if _, _, code := runCLI(t, "", "validate", filepath.Join(dir, "bad.ble")); code != 0 {
		t.Errorf("validate after repair: code %d", code)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "bad.ble.bak-*"))
	if len(backups) != 1 {
		t.Errorf("backups = %v", backups)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr string
	stdout, stderr, code = runCLI(t, "", "repair", filepath.Join(dir, "good.ble"), backups[0], filepath.Join(dir, "x.txt"))
	if code != 0 || strings.Contains(stdout, ".bak-") || !strings.Contains(stdout, "good.ble: valid") {
		t.Errorf("mixed paths: code %d, stdout %s, stderr %s", code, stdout, stderr)
	}
	if _, _, code := runCLI(t, "", "repair", filepath.Join(dir, "trunc.ble")); code != cliexit.Failed {
		t.Errorf("unrepairable: code %d", code)
	}
}
