package implementation

import (
	"fmt"
	"strings"
	"testing"
)

const themeSystem = `{
  "version": "1",
  "themes": {"mode": ["Light", "Dark"]},
  "variables": {
    "primary": {"type": "color", "value": [
      {"value": "#111111", "theme": {"mode": "Light"}},
      {"value": "#EEEEEE", "theme": {"mode": "Dark"}}]},
    "radius": {"type": "number", "value": 8},
    "gap": {"type": "number", "value": 4},
    "font": {"type": "string", "value": "Inter"}
  },
  "children": [],
  "blueline": {"schemaVersion": 1, "designSystem": {"title": "Theme"}}
}`

const themeCSS = `:root { --primary: #111; --radius: 8px; --font: "Inter"; --unrelated: 3; }
.dark { --primary: #EEEEEE; }`

// tokenProject is a project with a design system and a stylesheet, linked.
func tokenProject(t *testing.T) project {
	t.Helper()
	p := newProject(t, true)
	p.write(t, ".blueline/Theme.lib.ble", themeSystem)
	p.write(t, "src/theme.css", themeCSS)
	p.markTokens(t, "src/theme.css")
	return p
}

func (p project) markTokens(t *testing.T, code ...string) {
	t.Helper()
	d, err := LoadDesign(p.root, "Theme.lib.ble")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MarkTokens(p.root, p.root, "Theme.lib.ble", d, code); err != nil {
		t.Fatal(err)
	}
}

func (p project) checkTokens(t *testing.T) (Link, Check) {
	t.Helper()
	f, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	link, ok := f.Find("Theme.lib.ble", TokensNode)
	if !ok {
		t.Fatal("no tokens link")
	}
	d, err := LoadDesign(p.root, "Theme.lib.ble")
	if err != nil {
		t.Fatal(err)
	}
	check, err := link.Check(p.root, d)
	if err != nil {
		t.Fatal(err)
	}
	return link, check
}

func TestTokensHashFollowsAValueInAnyMode(t *testing.T) {
	for _, edit := range []struct{ from, to string }{
		{`"value": "#EEEEEE"`, `"value": "#FFFFFF"`},
		{`"value": 8`, `"value": 9`},
	} {
		p := tokenProject(t)
		p.write(t, ".blueline/Theme.lib.ble", strings.Replace(themeSystem, edit.from, edit.to, 1))
		if _, check := p.checkTokens(t); check.Status != DesignAhead {
			t.Errorf("after %q status = %s, want design_ahead", edit.to, check.Status)
		}
	}
}

func TestTokensCompareAStylesheetByValue(t *testing.T) {
	p := tokenProject(t)
	// Unrelated edits and a reformatted equal value do not flag the link.
	p.write(t, "src/theme.css", "/* theme */\n"+strings.Replace(themeCSS, "#111", "#111111", 1)+"\nbody { margin: 0 }\n")
	if _, check := p.checkTokens(t); check.Status != InSync {
		t.Fatalf("status = %s, want in_sync", check.Status)
	}

	p.write(t, "src/theme.css", strings.Replace(themeCSS, "--radius: 8px", "--radius: 12px", 1))
	_, check := p.checkTokens(t)
	if check.Status != Unverified || check.TokenDrift == nil {
		t.Fatalf("check = %+v, want unverified with drift", check)
	}
	if got := check.TokenDrift.Differs; len(got) != 1 || got[0].Token != "radius" || fmt.Sprintf("%v %v", got[0].Design, got[0].Code) != "8 12" {
		t.Errorf("differs = %+v", got)
	}
	// gap is in the system and not in the stylesheet; that alone flags nothing.
	if got := check.TokenDrift.Missing; len(got) != 1 || got[0] != "gap" {
		t.Errorf("missing = %v, want [gap]", got)
	}
}

func TestTokensDarkModeDrift(t *testing.T) {
	p := tokenProject(t)
	p.write(t, "src/theme.css", strings.Replace(themeCSS, "--primary: #EEEEEE", "--primary: #FFFFFF", 1))
	_, check := p.checkTokens(t)
	if got := check.TokenDrift.Differs; check.Status != Unverified || len(got) != 1 || got[0].Mode != "Dark" || got[0].Design != "#EEEEEE" {
		t.Fatalf("check = %+v", check)
	}
}

func TestTokensHashAThemeFileThatIsNotAStylesheet(t *testing.T) {
	p := tokenProject(t)
	p.write(t, "src/Theme.swift", "let radius = 8\n")
	p.markTokens(t, "src/Theme.swift")
	if _, check := p.checkTokens(t); check.Status != InSync || check.TokenDrift != nil {
		t.Fatalf("check = %+v", check)
	}
	p.write(t, "src/Theme.swift", "let radius = 9\n")
	if _, check := p.checkTokens(t); check.Status != Unverified {
		t.Fatalf("status = %s, want unverified", check.Status)
	}
}

func TestTokensCannotLinkAScreenFile(t *testing.T) {
	p := newProject(t, true)
	d, err := LoadDesign(p.root, p.design)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MarkTokens(p.root, p.root, p.design, d, []string{"src/Button.tsx"}); err == nil {
		t.Fatal("linked the tokens of a design that is not a design system")
	}
}

func TestDetailListsChangedTokensByMode(t *testing.T) {
	p := gitProject(t)
	p.write(t, ".blueline/Theme.lib.ble", themeSystem)
	p.write(t, "src/theme.css", themeCSS)
	p.markTokens(t, "src/theme.css")
	p.commit(t)
	p.write(t, ".blueline/Theme.lib.ble", strings.Replace(themeSystem, `"value": "#EEEEEE"`, `"value": "#FFFFFF"`, 1))

	link, check := p.checkTokens(t)
	d, err := LoadDesign(p.root, "Theme.lib.ble")
	if err != nil {
		t.Fatal(err)
	}
	got := link.Detail(p.root, p.root, d, check).Design
	if got == nil || got.Total != 1 {
		t.Fatalf("design detail = %+v", got)
	}
	if c := got.Changes[0]; c.Layer != "primary" || c.Property != "Dark" || c.Before != "#EEEEEE" || c.After != "#FFFFFF" {
		t.Errorf("change = %+v", c)
	}
}
