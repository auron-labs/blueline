package icons

import (
	"strings"
	"testing"
)

func resetIconifyEntries() {
	iconifyCache.Lock()
	defer iconifyCache.Unlock()
	iconifyCache.entries = map[string]iconifyEntry{}
}

func TestParseIconifyName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"mdi:home", "simple-line-icons:arrow-left", "carbon:ibm-cloud", "lucide:a-1",
		"twemoji:red-heart", "mdi:home2", "a:b",
	} {
		if got, ok := ParseIconifyName(name); !ok || got != name {
			t.Errorf("ParseIconifyName(%q) = %q, %v", name, got, ok)
		}
	}
	for _, name := range []string{
		"", "mdi", "mdi:", ":home", "mdi:home:extra", "MDI:home", "mdi:Home",
		"mdi--x:home", "mdi:home--x", "mdi:-home", "mdi:home-", "mdi:home_icon",
		"mdi:home icon", "mdi/home", "mdi::home",
	} {
		if got, ok := ParseIconifyName(name); ok {
			t.Errorf("ParseIconifyName(%q) = %q, true", name, got)
		}
	}
}

func TestResolveIconifyValidatesOnlyTheName(t *testing.T) {
	resetIconifyEntries()
	ref, problem := Resolve("mdi", "home")
	if problem != "" || ref.Name() != "mdi:home" {
		t.Fatalf("Resolve = %+v, %q", ref, problem)
	}
	if _, problem := Lookup("mdi", "home"); !strings.Contains(problem, "has not been loaded") {
		t.Errorf("unloaded Lookup problem = %q", problem)
	}
	for _, c := range []struct{ library, icon, problem string }{
		{"mdi", "Home", "not an Iconify icon name"},
		{"Material Symbols", "home", "not an Iconify icon set"},
		{"mdi", "", "no icon name"},
	} {
		if _, problem := Resolve(c.library, c.icon); !strings.Contains(problem, c.problem) {
			t.Errorf("Resolve(%q, %q) problem = %q, want %q", c.library, c.icon, problem, c.problem)
		}
	}
	if ref, _ := Resolve("", "house"); ref.Name() != "lucide:house" {
		t.Errorf("default library gave %q", ref.Name())
	}
}

const (
	iconifyMonoSVG    = `<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path fill="currentColor" d="M10 20v-6h4v6h5v-8h3L12 3L2 12h3v8z"/></svg>`
	iconifyPaletteSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36"><path fill="#dd2e44" d="M4 4h28v28H4z"/></svg>`
)

func TestStoreIconifySVGParsesMonotoneArtwork(t *testing.T) {
	resetIconifyEntries()
	if err := StoreIconifySVG("mdi:home", []byte(iconifyMonoSVG)); err != nil {
		t.Fatal(err)
	}
	ref, problem := Resolve("mdi", "home")
	if problem != "" {
		t.Fatal(problem)
	}
	if ref.SVG() == nil {
		t.Fatal("ready icon has no SVG")
	}
	if ref.PreservesColors() {
		t.Error("monotone artwork preserves its palette")
	}
	drawing, ok := ref.Drawing()
	if !ok {
		t.Fatal("ready icon has no drawing")
	}
	if drawing.ViewBox != "0 0 24 24" || !drawing.UsesCurrentColor || drawing.PreserveColors {
		t.Errorf("drawing = %+v", drawing)
	}
	if !strings.Contains(drawing.Inner, `fill="currentColor"`) || !strings.Contains(drawing.Inner, `<path`) {
		t.Errorf("inner = %q", drawing.Inner)
	}
	if got := IconifyStatusOf("mdi:home"); got.State != IconifyReady {
		t.Errorf("status = %+v", got)
	}
	if _, problem := Lookup("mdi", "home"); problem != "" {
		t.Errorf("ready Lookup problem = %q", problem)
	}
}

func TestStoreIconifySVGDetectsHardcodedPalette(t *testing.T) {
	resetIconifyEntries()
	if err := StoreIconifySVG("twemoji:red-heart", []byte(iconifyPaletteSVG)); err != nil {
		t.Fatal(err)
	}
	ref, _ := Resolve("twemoji", "red-heart")
	if !ref.PreservesColors() {
		t.Fatal("hardcoded palette does not preserve its colours")
	}
	drawing, _ := ref.Drawing()
	if drawing.UsesCurrentColor || !drawing.PreserveColors {
		t.Errorf("drawing = %+v", drawing)
	}
}

func TestStoreIconifySVGRejectsMalformedAndUnusableArtwork(t *testing.T) {
	for _, tc := range []struct {
		name, svg, want string
	}{
		{"malformed", `<svg viewBox="0 0 24 24"><path`, "malformed SVG"},
		{"no viewBox", `<svg><path d="M0 0h1v1H0z"/></svg>`, "no viewBox"},
		{"bad viewBox", `<svg viewBox="0 0 0 24"><path d="M0 0h1v1H0z"/></svg>`, "unusable"},
		{"empty", `<svg viewBox="0 0 24 24"></svg>`, "no artwork"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetIconifyEntries()
			err := StoreIconifySVG("mdi:bad", []byte(tc.svg))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if got := IconifyStatusOf("mdi:bad"); got.State != IconifyFailed || !strings.Contains(got.Problem, tc.want) {
				t.Errorf("status = %+v", got)
			}
		})
	}
}

func TestIconifyLoadStates(t *testing.T) {
	resetIconifyEntries()
	StartIconifyLoad("mdi:loading")
	if got := IconifyStatusOf("mdi:loading"); got.State != IconifyLoading {
		t.Errorf("loading status = %+v", got)
	}
	if _, problem := Lookup("mdi", "loading"); !strings.Contains(problem, "still loading") {
		t.Errorf("loading problem = %q", problem)
	}
	FailIconifyLoad("mdi:loading", "offline", false)
	if got := IconifyStatusOf("mdi:loading"); got.State != IconifyFailed || got.Problem != "offline" {
		t.Errorf("failed status = %+v", got)
	}
	if _, problem := Lookup("mdi", "loading"); !strings.Contains(problem, "offline") {
		t.Errorf("failed problem = %q", problem)
	}
	FailIconifyLoad("mdi:missing", "not found", true)
	if got := IconifyStatusOf("mdi:missing"); got.State != IconifyMissing {
		t.Errorf("missing status = %+v", got)
	}
	if _, problem := Lookup("mdi", "missing"); !strings.Contains(problem, "no Iconify icon") {
		t.Errorf("missing problem = %q", problem)
	}
}

func TestIconifyExtractionOmitsScriptAndEventHandlers(t *testing.T) {
	resetIconifyEntries()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><?x a><script>alert(6)</script>?><!-- note --><script>alert(1)</script><style>.leak{fill:red}</style><defs><path id="shape" d="M1 1h2v2H1z"/></defs><use href="#shape"/><g onclick="alert(2)"><a href="java&#x09;script:alert(3)"><animate attributeName="href" values="javascript:alert(4)"/><set attributeName="href" to="javascript:alert(5)"/><path fill="currentColor" d="M0 0h1v1H0z"/></a></g><p><img src="x"/><meta http-equiv="refresh" content="0"/></p></svg>`
	if err := StoreIconifySVG("mdi:safe", []byte(svg)); err != nil {
		t.Fatal(err)
	}
	ref, _ := Resolve("mdi", "safe")
	drawing, _ := ref.Drawing()
	for _, bad := range []string{"script", "onclick", "javascript:", "<style", "<animate", "<set", "<?", "<!", "<p>", "<img", "<meta"} {
		if strings.Contains(drawing.Inner, bad) {
			t.Errorf("inner contains %q: %s", bad, drawing.Inner)
		}
	}
	if !strings.Contains(drawing.Inner, `<path`) {
		t.Errorf("artwork was removed: %s", drawing.Inner)
	}
	if !strings.Contains(drawing.Inner, `<use href="#shape"`) {
		t.Errorf("internal use reference was removed: %s", drawing.Inner)
	}
}

func TestIconifyExtractionOmitsExternalResources(t *testing.T) {
	resetIconifyEntries()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><defs><linearGradient id="grad"><stop offset="0" stop-color="#fff"/></linearGradient></defs><path fill="url('#grad')" stroke="url(https://example.test/paint.svg#x)" style="fill:url(#grad);stroke-width:2" d="M0 0h1v1H0z"/><image href="https://example.test/pixel.png"/><g mask="url(https://example.test/m.svg#m)" filter="url(https://example.test/f.svg#f)" style="fill:\75 rl(https://example.test/e.svg)"/></svg>`
	if err := StoreIconifySVG("mdi:resources", []byte(svg)); err != nil {
		t.Fatal(err)
	}
	ref, _ := Resolve("mdi", "resources")
	drawing, _ := ref.Drawing()
	if !strings.Contains(drawing.Inner, `fill="url('#grad')"`) || !strings.Contains(drawing.Inner, `fill:url(#grad)`) {
		t.Errorf("internal paint references were removed: %s", drawing.Inner)
	}
	for _, bad := range []string{"https://example.test"} {
		if strings.Contains(drawing.Inner, bad) {
			t.Errorf("inner contains external resource %q: %s", bad, drawing.Inner)
		}
	}
}

func TestIconifyExtractionRewritesXlinkHref(t *testing.T) {
	resetIconifyEntries()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 24 24"><defs><path id="p" d="M0 0h1v1H0z"/></defs><use xlink:href="#p"/></svg>`
	if err := StoreIconifySVG("mdi:xlink", []byte(svg)); err != nil {
		t.Fatal(err)
	}
	ref, _ := Resolve("mdi", "xlink")
	drawing, _ := ref.Drawing()
	if !strings.Contains(drawing.Inner, `<use href="#p">`) || strings.Contains(drawing.Inner, "xlink") {
		t.Errorf("xlink:href was not rewritten to href: %s", drawing.Inner)
	}
}
