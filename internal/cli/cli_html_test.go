package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// writeHTMLDesign puts the markup package's sample design, as d.pen, and its
// image in a new folder and returns the folder.
func writeHTMLDesign(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for source, name := range map[string]string{"design.pen": "d.pen", "photo.png": "photo.png"} {
		data, err := os.ReadFile(filepath.Join("..", "markup", "testdata", source))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCLIExportHTMLOptions(t *testing.T) {
	dir := writeHTMLDesign(t)
	file := filepath.Join(dir, "d.pen")
	site := filepath.Join(dir, "site")
	for _, args := range [][]string{
		{"export", file, "-f", "html", "-o", site, "--html-mode", "tailwind", "--scaffold", "project", "--assets", "files"},
		{"export", file, "-f", "html", "-o", filepath.Join(dir, "p.html")},
	} {
		if handled, code := Run(args); !handled || code != 0 {
			t.Fatalf("%v exited %d", args, code)
		}
	}
	if _, err := os.Stat(filepath.Join(site, "input.css")); err != nil {
		t.Error(err)
	}
	for _, args := range [][]string{
		{"export", file, "-f", "html", "--html-mode", "css"},
		{"export", file, "-f", "html", "--assets", "inline"},
		{"export", file, "-f", "html", "--scaffold", "folder"},
		{"export", file, "-f", "png", "--scaffold", "project"},
	} {
		if _, code := Run(args); code == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}

func TestCLIExportReactOptions(t *testing.T) {
	dir := writeHTMLDesign(t)
	file := filepath.Join(dir, "d.pen")
	if _, code := Run([]string{"export", file, "-f", "html", "--html-mode", "react-tailwind"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "d.tsx")); err != nil {
		t.Error(err)
	}
	if _, code := Run([]string{"export", file, "-f", "html", "--html-mode", "react", "--scaffold", "project", "-o", filepath.Join(dir, "p")}); code == 0 {
		t.Error("a React project scaffold exited 0")
	}
}
