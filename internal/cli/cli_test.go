package cli

import (
	"blueline/internal/buildinfo"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHeadlessCLI covers validate, info, export.
func TestHeadlessCLI(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.ble")
	if err := os.WriteFile(bad, []byte(`{"version":"1","children":[{"id":"a","type":"nope"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"validate", bad}); code == 0 {
		t.Fatalf("validate bad: code=%d", code)
	}
	good := filepath.Join(dir, "ok.ble")
	if err := os.WriteFile(good, []byte(`{"version":"1","children":[{"id":"r","type":"rectangle","x":0,"y":0,"width":10,"height":10,"fill":"#F00"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"validate", good}); code != 0 {
		t.Fatalf("validate good: %d", code)
	}
	out := filepath.Join(dir, "out.svg")
	if code := Run([]string{"export", good, "-f", "svg", "-o", out}); code != 0 {
		t.Fatalf("export: %d", code)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "<rect") {
		t.Fatalf("cli export: %v", err)
	}
}

func TestRunDispatch(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		code    int
		wantOut string
		wantErr string
	}{
		{"no arguments", nil, 0, "Available Commands", ""},
		{"help", []string{"help"}, 0, "Available Commands", ""},
		{"short help flag", []string{"-h"}, 0, "Available Commands", ""},
		{"version", []string{"version"}, 0, "blueline-cli ", ""},
		{"version flag", []string{"--version"}, 0, "blueline-cli ", ""},
		{"unknown command", []string{"exprot", "x.ble"}, 2, "", `blueline-cli: unknown command "exprot"`},
		{"unknown flag", []string{"--bogus"}, 2, "", `blueline-cli: unknown flag: --bogus`},
		{"unknown command flag", []string{"info", "--bogus", "x.ble"}, 2, "", `unknown flag: --bogus`},
		{"missing argument", []string{"validate"}, 2, "", "accepts 1 arg(s), received 0"},
		{"missing required flag", []string{"interactive"}, 2, "", `required flag(s) "in" not set`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, errOut, code := runCLI(t, "", tt.args...)
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d", code, tt.code)
			}
			if !strings.Contains(out, tt.wantOut) {
				t.Errorf("stdout %q lacks %q", out, tt.wantOut)
			}
			if !strings.Contains(errOut, tt.wantErr) {
				t.Errorf("stderr %q lacks %q", errOut, tt.wantErr)
			}
			if tt.code == 2 && !strings.Contains(errOut, "--help") {
				t.Errorf("stderr lacks usage hint: %q", errOut)
			}
			if tt.code == 2 && out != "" {
				t.Errorf("unexpected stdout %q", out)
			}
		})
	}
}

func TestVersionOutputFormat(t *testing.T) {
	want := "blueline-cli " + buildinfo.String() + "\n"
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		out, _, code := runCLI(t, "", args...)
		if code != 0 || out != want {
			t.Errorf("%v: code=%d out=%q, want %q", args, code, out, want)
		}
	}
}

func TestExportForAgentsExcludesOtherOutputFlags(t *testing.T) {
	file := filepath.Join(t.TempDir(), "d.ble")
	if err := os.WriteFile(file, []byte(exportDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, other := range [][]string{{"-f", "png"}, {"--export-type", "png"}, {"-o", "x.png"}, {"--node", "home"}, {"--slides"}, {"--html-mode", "plain"}, {"--assets", "embed"}, {"--scaffold", "single"}} {
		_, errOut, code := runCLI(t, "", append([]string{"export", file, "--for-agents"}, other...)...)
		if code != 2 || !strings.Contains(errOut, "for-agents") {
			t.Errorf("%v: code=%d err=%q", other, code, errOut)
		}
	}
}

// import without --project lands in the project root, not the subdirectory the
// command ran in.
func TestImportDefaultsToProjectRoot(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	pen := filepath.Join(t.TempDir(), "in.pen")
	if err := os.WriteFile(pen, []byte(`{"version":"2.22","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if _, errOut, code := runCLI(t, "", "import", pen); code != 0 {
		t.Fatalf("import: code %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(sub, ".blueline")); !os.IsNotExist(err) {
		t.Fatalf("design folder made in the subdirectory: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(repo, ".blueline")); err != nil || len(entries) != 1 {
		t.Fatalf("project root design folder: %v %v", entries, err)
	}
}
