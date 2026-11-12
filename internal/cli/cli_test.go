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
	bad := filepath.Join(dir, "bad.mqt")
	if err := os.WriteFile(bad, []byte(`{"version":"1","children":[{"id":"a","type":"nope"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"validate", bad}); code == 0 {
		t.Fatalf("validate bad: code=%d", code)
	}
	good := filepath.Join(dir, "ok.mqt")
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
		{"no arguments", nil, 0, "maquette-cli export", ""},
		{"help", []string{"help"}, 0, "maquette-cli export", ""},
		{"short help flag", []string{"-h"}, 0, "maquette-cli export", ""},
		{"version", []string{"version"}, 0, "maquette-cli ", ""},
		{"version flag", []string{"--version"}, 0, "maquette-cli ", ""},
		{"unknown command", []string{"exprot", "x.mqt"}, 2, "", `maquette-cli: unknown command "exprot"`},
		{"unknown flag", []string{"--bogus"}, 2, "", `maquette-cli: unknown command "--bogus"`},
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
			if tt.code == 2 && !strings.Contains(errOut, "maquette-cli export") {
				t.Errorf("stderr lacks usage: %q", errOut)
			}
			if tt.code == 2 && out != "" {
				t.Errorf("unexpected stdout %q", out)
			}
		})
	}
}
