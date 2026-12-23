package cli

import (
	"blueline/internal/buildinfo"
	"blueline/internal/toolhost"
	"blueline/internal/toolspec"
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
		{"version flag", []string{"--version"}, 0, "blueline-cli ", ""},
		{"unknown command", []string{"exprot", "x.ble"}, 2, "", `Error: unknown command "exprot"`},
		{"unknown flag", []string{"--bogus"}, 2, "", `Error: unknown flag: --bogus`},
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
			if tt.code == 2 && !strings.Contains(errOut, "--help") && !strings.Contains(errOut, "Usage:") {
				t.Errorf("stderr lacks usage: %q", errOut)
			}
			if tt.code == 2 && out != "" {
				t.Errorf("unexpected stdout %q", out)
			}
		})
	}
}

func TestVersionOutputFormat(t *testing.T) {
	want := "blueline-cli " + buildinfo.String() + "\n"
	for _, args := range [][]string{{"--version"}, {"-v"}} {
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
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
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

func TestConfigSetsFlagDefaults(t *testing.T) {
	good := filepath.Join(t.TempDir(), "d.ble")
	if err := os.WriteFile(good, []byte(exportDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfg, []byte("export:\n  export-type: svg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")

	// The file sets the format; the environment beats the file; the command
	// line beats both.
	for _, tt := range []struct {
		env, flag, want string
	}{
		{"", "", "<svg"},
		{"html", "", "<html"},
		{"html", "svg", "<svg"},
	} {
		if tt.env != "" {
			t.Setenv("BLUELINE_EXPORT_EXPORT_TYPE", tt.env)
		}
		args := []string{"--config", cfg, "export", good, "-o", out}
		if tt.flag != "" {
			args = append(args, "-f", tt.flag)
		}
		if _, errOut, code := runCLI(t, "", args...); code != 0 {
			t.Fatalf("%+v: code %d: %s", tt, code, errOut)
		}
		if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), tt.want) {
			t.Fatalf("%+v: output %q, %v", tt, b, err)
		}
	}
}

func TestConfigErrors(t *testing.T) {
	dir := t.TempDir()
	if _, errOut, code := runCLI(t, "", "--config", filepath.Join(dir, "missing.yaml"), "daemon", "status"); code != 1 || !strings.Contains(errOut, "config:") {
		t.Errorf("missing config file: code=%d err=%q", code, errOut)
	}
	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("serve:\n  port: nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runCLI(t, "", "--config", bad, "serve", "--help"); code != 0 {
		t.Errorf("help: code=%d err=%q", code, errOut)
	}
	if _, errOut, code := runCLI(t, "", "--config", bad, "daemon", "status"); code != 0 {
		t.Errorf("unrelated command: code=%d err=%q", code, errOut)
	}
	if _, errOut, code := runCLI(t, "", "--config", bad, "serve"); code != 1 || !strings.Contains(errOut, "serve.port") {
		t.Errorf("bad value: code=%d err=%q", code, errOut)
	}
}

// The interactive help names tools and a skill file other packages own; this
// fails when one of them is renamed.
func TestInteractiveHelpNamesWhatExists(t *testing.T) {
	for _, tool := range []string{"read_skill", "execute", "save"} {
		if !strings.Contains(interactiveHelp, tool) {
			t.Fatalf("the help no longer names %s; update this test", tool)
		}
		if _, ok := toolspec.Lookup(tool); !ok {
			t.Errorf("the help names %s, which is not a tool", tool)
		}
	}
	if strings.HasPrefix(toolhost.ReadSkill("execute.md"), "no such skill file") {
		t.Error("the help names execute.md, which is not a bundled skill")
	}
}
