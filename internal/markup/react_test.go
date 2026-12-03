package markup

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"strings"
	"testing"
)

func reactOf(t *testing.T, src Source, mode string, ids ...string) string {
	t.Helper()
	src.Roots = nil
	for _, id := range ids {
		src.Roots = append(src.Roots, src.Layout.Find(id))
	}
	out, err := Build(src, Options{Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	return string(out.Files[componentFile])
}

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

func TestReactExportOfEverySupportedLayer(t *testing.T) {
	src, _ := htmlSource(t)
	code := reactOf(t, src, ModeReact, "list", "grad", "photo")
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
		i := strings.Index(root, "<div data-component")
		if i < 0 {
			t.Errorf("component lacks its root div: %.80s", root)
			continue
		}
		line := root[i:]
		if j := strings.Index(line, "\n"); j >= 0 {
			line = line[:j]
		}
		if strings.Contains(line, "left:") || !strings.Contains(line, `position: "relative"`) {
			t.Errorf("root keeps its canvas offset: %s", line)
		}
	}
}

func TestReactTailwindUsesClassesAndThemeHeader(t *testing.T) {
	src, _ := htmlSource(t)
	code := reactOf(t, src, ModeReactTailwind, "list")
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
	src, _ := htmlSource(t)
	src.Layout.Find("title").Node.Set("content", "a {b} <i> \"q\" & c\nnext")
	code := reactOf(t, src, ModeReact, "list")
	if !strings.Contains(code, `{"a {b} <i> \"q\" & c\nnext"}`) {
		t.Errorf("text not a JS string literal:\n%s", code)
	}
}

func TestReactExportConvertsIconifyArtworkToJSX(t *testing.T) {
	const name = "mdi:react-jsx"
	artwork := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 24 24"><defs><path id="a" d="M0 0h24v24H0z"/></defs><!-- c --><use xlink:href="#a" class="x" style="opacity:.5; mask-type:alpha"/></svg>`
	if err := icons.StoreIconifySVG(name, []byte(artwork)); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","width":40,"height":40,"children":[{"id":"icon","type":"icon","width":24,"height":24,"library":"mdi","icon":"`+strings.TrimPrefix(name, "mdi:")+`"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out, err := Build(sourceOf(doc), Options{Mode: ModeReact})
	if err != nil {
		t.Fatal(err)
	}
	code := string(out.Files[componentFile])
	for _, bad := range []string{"<!--", "xlink:", "class=", `style="opacity`} {
		if strings.Contains(code, bad) {
			t.Errorf("output contains non-JSX %q:\n%s", bad, code)
		}
	}
	for _, want := range []string{"<use href=\"#a-i", "className=\"x\"", "style={{ opacity: .5, maskType: \"alpha\" }}"} {
		if !strings.Contains(code, want) {
			t.Errorf("output lacks %q:\n%s", want, code)
		}
	}
}
