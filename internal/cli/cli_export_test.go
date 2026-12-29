package cli

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const exportDoc = `{"version":"1","children":[
	{"type":"frame","id":"home","name":"Home","x":0,"y":0,"width":200,"height":120,"fill":"#FFFFFF","children":[
		{"type":"rectangle","id":"hero","name":"Hero","x":10,"y":10,"width":80,"height":40,"fill":"#336699"}]}]}`

func TestCLIExportForAgents(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "home.ble")
	if err := os.WriteFile(file, []byte(exportDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "for-agents")
	if code := Run([]string{"export", file, "--for-agents", "--out-dir", out}); code != 0 {
		t.Fatalf("export exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"export", file, "--for-agents", "-f", "svg"}); code == 0 {
		t.Fatal("--for-agents accepted a format")
	}
}

func TestCLIExportForAgentsAll(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	if err := os.MkdirAll(designs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"My Design.ble", "Other.ble"} {
		if err := os.WriteFile(filepath.Join(designs, name), []byte(exportDoc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(root, "out")
	if code := Run([]string{"export", filepath.Join(designs, "Other.ble"), "--for-agents", "--all", "--out-dir", out}); code != 0 {
		t.Fatalf("export exit %d", code)
	}
	for _, slug := range []string{"my-design", "other"} {
		if _, err := os.Stat(filepath.Join(out, slug, "manifest.json")); err != nil {
			t.Error(err)
		}
	}
	if code := Run([]string{"export", filepath.Join(designs, "Other.ble"), "--all"}); code != 2 {
		t.Fatalf("--all without --for-agents: exit %d, want 2", code)
	}
}

func TestCLIExportFormatsAndFailures(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "d.ble")
	if err := os.WriteFile(src, []byte(`{"version":"1","children":[
		{"type":"frame","id":"a","name":"Card","x":0,"y":0,"width":200,"height":120,"fill":"#3366FF"},
		{"type":"frame","id":"b","name":"Card","x":300,"y":0,"width":80,"height":60,"fill":"#FF0000"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := func(want string, args ...string) {
		t.Helper()
		if code := Run(append([]string{"export", src}, args...)); code != 0 {
			t.Errorf("export %v: exit %d", args, code)
		} else if st, err := os.Stat(filepath.Join(dir, want)); err != nil || st.Size() == 0 {
			t.Errorf("export %v wrote no %s", args, want)
		}
	}
	ok("a.webp", "-f", "webp", "--node", "a", "-o", filepath.Join(dir, "a.webp"))
	ok("noext", "-f", "webp", "-o", filepath.Join(dir, "noext"))
	ok("all.pdf", "-o", filepath.Join(dir, "all.pdf"))
	ok("pages.pdf", "-f", "pdf", "--node", "b,a", "--scale", "1", "-o", filepath.Join(dir, "pages.pdf"))
	ok("layers.zip", "--node", "a,b", "-f", "jpg", "-o", filepath.Join(dir, "layers.zip"))
	ok("slides.pdf", "--slides", "-o", filepath.Join(dir, "slides.pdf"))
	ok("d.pdf", "--slides")

	data, _ := os.ReadFile(filepath.Join(dir, "pages.pdf"))
	boxes := regexp.MustCompile(`/MediaBox \[0 0 ([\d.]+) ([\d.]+)\]`).FindAllSubmatch(data, -1)
	sizes := make([]string, 0, len(boxes))
	for _, m := range boxes {
		sizes = append(sizes, string(m[1])+"x"+string(m[2]))
	}
	if len(sizes) != 2 || sizes[0] != "80x60" || sizes[1] != "200x120" {
		t.Errorf("--node b,a pages are %v, want b then a", sizes)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "noext")); !bytes.HasPrefix(b, []byte("RIFF")) {
		t.Error("-f webp without an extension should still write WEBP")
	}

	fails := map[string][]string{
		"unknown format":      {"-f", "tiff", "-o", filepath.Join(dir, "f1")},
		"unknown node":        {"--node", "nope", "-f", "pdf", "-o", filepath.Join(dir, "f2.pdf")},
		"zip without layers":  {"-o", filepath.Join(dir, "f3.zip")},
		"zip of pdf":          {"--node", "a", "-f", "pdf", "-o", filepath.Join(dir, "f4.zip")},
		"bad scale":           {"--scale", "0", "-o", filepath.Join(dir, "f5.png")},
		"slides as svg":       {"--slides", "-f", "svg", "-o", filepath.Join(dir, "f6.svg")},
		"node with slides":    {"--node", "a", "--slides", "-o", filepath.Join(dir, "f7.pdf")},
		"unwritable location": {"-f", "webp", "-o", filepath.Join(dir, "missing", "f8.webp")},
	}
	for name, args := range fails {
		if code := Run(append([]string{"export", src}, args...)); code == 0 {
			t.Errorf("%s: want a nonzero exit", name)
		}
	}
}

func TestCLIExportAtBreakpointAndWidth(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "d.ble")
	if err := os.WriteFile(src, []byte(`{"version":"1",
		"blueline":{"schemaVersion":1,"responsive":{"home":{"breakpoints":[
			{"id":"mobile","maxWidth":120,"previewWidth":100,"previewHeight":80}]}}},
		"children":[{"type":"frame","id":"home","width":200,"height":120,"fill":"#FFFFFF"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "home.png")
	export := func(args ...string) int {
		return Run(append([]string{"export", src, "-o", out, "--scale", "1"}, args...))
	}
	for _, at := range []struct {
		args []string
		want image.Point
	}{
		{[]string{"--node", "home", "--breakpoint", "mobile"}, image.Pt(100, 80)},
		{[]string{"--node", "home", "--width", "150"}, image.Pt(150, 120)},
	} {
		if code := export(at.args...); code != 0 {
			t.Fatalf("export %v: exit %d", at.args, code)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if got := image.Pt(config.Width, config.Height); got != at.want {
			t.Errorf("export %v = %v, want %v", at.args, got, at.want)
		}
	}
	for _, args := range [][]string{
		{"--breakpoint", "mobile"},
		{"--node", "home", "--breakpoint", "watch"},
		{"--node", "home", "--width", "-1"},
		{"--node", "home", "--width", "100", "--breakpoint", "mobile"},
	} {
		if code := export(args...); code == 0 {
			t.Errorf("export %v succeeded", args)
		}
	}
}
