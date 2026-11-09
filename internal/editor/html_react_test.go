package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

func TestComponentName(t *testing.T) {
	used := map[string]bool{}
	for name, want := range map[string]string{
		"hero card":    "HeroCard",
		"3d-badge":     "Layer3dBadge",
		"  ":           "Component",
		"日本語":          "Component",
		"nav_bar/main": "NavBarMain",
	} {
		if got := componentName(name, map[string]bool{}); got != want {
			t.Errorf("componentName(%q) = %q, want %q", name, got, want)
		}
	}
	if a, b := componentName("Card", used), componentName("card", used); a == b {
		t.Errorf("duplicate component name %q", a)
	}
}

func reactOf(t *testing.T, s *session, mode string) string {
	t.Helper()
	out, err := s.buildHTML(htmlOptions{Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	return string(out.Files[componentFile])
}

func TestReactExportOfEverySupportedLayer(t *testing.T) {
	s, _ := htmlSession(t)
	s.selectByID([]string{"list", "grad", "photo"})
	code := reactOf(t, s, htmlReact)
	for _, want := range []string{
		"export function List()", "export function Grad()", "export function Photo()",
		`borderRadius: "var(--radius-md)"`, // a bound value stays a custom property
		"const tokens = `",                 // whose definition ships with the file
		"<style>{tokens + ",                // and travels inside each component
		`{"Hello <b>"}</div>`,              // text is a JS string, never markup
		`strokeLinecap="round"`,            // svg attributes are camelCased
		"gap: 8,",                          // lengths are numbers React gives a unit
		`lineHeight: 1.4`,                  // unitless values stay unitless
		`/>`,                               // void tags self-close
		"data:image/png;base64,",           // images are embedded
	} {
		if !strings.Contains(code, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, bad := range []string{"class=", "stroke-linecap", ` style="`, "<img>", "</img>"} {
		if strings.Contains(code, bad) {
			t.Errorf("output contains %q", bad)
		}
	}
	// Each component's root sits in flow instead of at its canvas offset.
	for _, root := range strings.Split(code, "export function ")[1:] {
		line := root[strings.Index(root, "<div data-component"):]
		line = line[:strings.Index(line, "\n")]
		if strings.Contains(line, "left:") || !strings.Contains(line, `position: "relative"`) {
			t.Errorf("root keeps its canvas offset: %s", line)
		}
	}
}

func TestReactTailwindUsesClassesAndThemeHeader(t *testing.T) {
	s, _ := htmlSession(t)
	s.selectByID([]string{"list"})
	code := reactOf(t, s, htmlReactTailwind)
	for _, want := range []string{"className=\"", "@theme static", "--color-brand"} {
		if !strings.Contains(code, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(code, "style={{") || strings.Contains(code, "<style>") {
		t.Error("Tailwind output carries inline styles")
	}
}

func TestReactTextEscapesMarkupBracesAndNewlines(t *testing.T) {
	s, _ := htmlSession(t)
	var title *pen.Node
	for _, e := range s.roots[0].Children[0].Children {
		if e.Node.ID == "title" {
			title = e.Node
		}
	}
	title.Props["content"] = "a {b} <i> \"q\" & c\nnext"
	s.refresh()
	s.selectByID([]string{"list"})
	code := reactOf(t, s, htmlReact)
	if !strings.Contains(code, `{"a {b} <i> \"q\" & c\nnext"}`) {
		t.Errorf("text not a JS string literal:\n%s", code)
	}
}

func TestReactCopyFallsBackToEveryTopLevelLayer(t *testing.T) {
	s, _ := htmlSession(t)
	s.sel = nil
	code, err := s.selectionReact(htmlReact)
	if err != nil || !strings.Contains(code, "export function Board()") {
		t.Fatalf("%v\n%s", err, code)
	}
}

func TestReactExportFilesAndCLI(t *testing.T) {
	s, dir := htmlSession(t)
	s.selectByID([]string{"photo"})
	out := filepath.Join(t.TempDir(), "photo.tsx")
	if _, err := s.ExportHTMLAs(out, htmlOptions{Mode: htmlReact, Assets: assetsFiles}); err != nil {
		t.Fatal(err)
	}
	code, _ := os.ReadFile(out)
	if !strings.Contains(string(code), `src="assets/photo.png"`) {
		t.Errorf("image not referenced from assets:\n%s", code)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(out), "assets", "photo.png")); err != nil {
		t.Error(err)
	}

	file := filepath.Join(dir, "d.pen")
	os.WriteFile(file, []byte(htmlFixture), 0o644)
	if _, code := RunCLI([]string{"export", file, "-f", "html", "--html-mode", "react-tailwind"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "d.tsx")); err != nil {
		t.Error(err)
	}
	if _, code := RunCLI([]string{"export", file, "-f", "html", "--html-mode", "react", "--scaffold", "project", "-o", filepath.Join(dir, "p")}); code == 0 {
		t.Error("a React project scaffold exited 0")
	}
}
