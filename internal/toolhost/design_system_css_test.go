package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"path/filepath"
	"strings"
	"testing"
)

const siteCSS = `
/* tokens */
:root {
  --brand: #1F6FEB;
  --surface: hsl(0 0% 100%);
  --text: rgb(15 23 42);
  --action: var(--brand);
  --radius: 0.5rem;
  --gap: 12px;
  --leading: 1.5;
  --font-sans: Inter, system-ui, sans-serif;
}
.dark {
  --surface: oklch(0.2 0 0);
  --text: #F8FAFC;
  --glow: #FFFFFF22;
}
.card { --card-pad: 4px; }
`

func newBrandSystem(t *testing.T, f *updateFixture) (string, *session.Session) {
	t.Helper()
	out, errText := f.call("create_design_system", map[string]any{"title": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	path := out["filePath"].(string)
	return path, f.h.sessions[path]
}

func evalIn(t *testing.T, s *session.Session, name, mode string) any {
	t.Helper()
	v, err := s.Doc.Eval("$"+name, ble.Theme{"mode": mode})
	if err != nil {
		t.Fatalf("$%s in %s: %v", name, mode, err)
	}
	return v
}

func TestImportCSSVariablesMapsSelectorsToModesInOneUndoStep(t *testing.T) {
	f := newUpdateFixture(t)
	path, s := newBrandSystem(t, f)
	before, depth := docBytes(t, s), s.WS.UndoDepth()

	out, errText := f.call("import_css_variables", map[string]any{"filePath": path, "css": siteCSS})
	if errText != "" {
		t.Fatal(errText)
	}
	if got := strings.Join(s.Doc.Themes["mode"], ","); got != "Light,Dark" || out["imported"] != float64(9) {
		t.Fatalf("modes %q, result %v", got, out)
	}
	for name, want := range map[string][2]any{
		"brand":   {"#1F6FEB", "#1F6FEB"}, // only :root, so Dark copies it
		"surface": {"#FFFFFF", "#161616"},
		"text":    {"#0F172A", "#F8FAFC"},
		"action":  {"#1F6FEB", "#1F6FEB"},
		"radius":  {8.0, 8.0},
		"gap":     {12.0, 12.0},
		"leading": {1.5, 1.5},
		"glow":    {"#FFFFFF22", "#FFFFFF22"}, // only a dark block declares it
	} {
		if light, dark := evalIn(t, s, name, "Light"), evalIn(t, s, name, "Dark"); light != want[0] || dark != want[1] {
			t.Errorf("%s: Light %v Dark %v, want %v", name, light, dark, want)
		}
	}
	if v, _ := s.Doc.VariableValue("action", ble.Theme{"mode": "Dark"}); v != "$brand" {
		t.Errorf("var(--brand) should be an alias, got %v", v)
	}
	if s.Doc.Variables["font-sans"].Type != "string" || s.Doc.Variables["card-pad"] != nil {
		t.Errorf("font stack or component-scoped property wrong: %+v", s.Doc.Variables)
	}
	if diags, _ := out["diagnostics"].([]any); len(diags) != 1 || !strings.Contains(diags[0].(map[string]any)["message"].(string), ".card") {
		t.Errorf("the skipped .card block should be reported: %v", out["diagnostics"])
	}
	if s.WS.UndoDepth() != depth+1 {
		t.Fatalf("undo depth %d, want one step", s.WS.UndoDepth())
	}
	s.WS.Undo()
	if docBytes(t, s) != before {
		t.Fatal("one undo should remove the whole import, modes included")
	}
}

func TestImportCSSVariablesUsesExistingModesAndNamedMode(t *testing.T) {
	f := newUpdateFixture(t) // modes Cabinet, Console
	css := `:root{--ink:#111111} [data-theme="dark"]{--ink:#EEEEEE} @media (prefers-color-scheme: dark){:root:not([data-theme="light"]){--wash:#010101}}`

	if _, errText := f.call("import_css_variables", map[string]any{"filePath": f.path, "css": css}); errText != "" {
		t.Fatal(errText)
	}
	if strings.Join(f.s.Doc.Themes["mode"], ",") != "Cabinet,Console,Dark" {
		t.Fatalf("modes %v", f.s.Doc.Themes["mode"])
	}
	if f.value("ink", "Cabinet") != "#111111" || f.value("ink", "Console") != "#111111" || f.value("ink", "Dark") != "#EEEEEE" || f.value("wash", "Dark") != "#010101" {
		t.Fatal("selectors went to the wrong modes")
	}

	if _, errText := f.call("import_css_variables", map[string]any{"filePath": f.path, "css": ":root{--ink:#222222}", "mode": "Console"}); errText != "" {
		t.Fatal(errText)
	}
	if f.value("ink", "Console") != "#222222" || f.value("ink", "Cabinet") != "#111111" {
		t.Fatal("mode did not select where unscoped declarations go")
	}
}

func TestImportCSSVariablesRejectionsLeaveTheSystemUnchanged(t *testing.T) {
	f := newUpdateFixture(t)
	design, _ := f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	before, depth := f.bytes(), f.s.WS.UndoDepth()
	for name, args := range map[string]map[string]any{
		"unclosed rule":        {"filePath": f.path, "css": ":root { --a: #fff"},
		"stray brace":          {"filePath": f.path, "css": "}"},
		"no custom properties": {"filePath": f.path, "css": ":root { color: red }"},
		"only component scope": {"filePath": f.path, "css": ".card { --pad: 4px }"},
		"only a width query":   {"filePath": f.path, "css": "@media (min-width: 40em) { :root { --pad: 4px } }"},
		"only keywords":        {"filePath": f.path, "css": ":root { --pad: initial }"},
		"empty":                {"filePath": f.path, "css": "  "},
		"a design":             {"filePath": design["filePath"], "css": ":root{--a:1}"},
		"outside the project":  {"filePath": filepath.Join(t.TempDir(), "X.lib.ble"), "css": ":root{--a:1}"},
	} {
		if _, errText := f.call("import_css_variables", args); errText == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	if f.bytes() != before || f.s.WS.UndoDepth() != depth {
		t.Fatal("a rejected import changed the system")
	}
	if _, errText := f.call("import_css_variables", map[string]any{"filePath": f.path, "css": ".card { --pad: 4px }"}); !strings.Contains(errText, ".card") || !strings.Contains(errText, "nothing was changed") {
		t.Errorf("error should name the skipped selector: %q", errText)
	}
}

func TestImportCSSVariablesInAnAgentTurnIsOneUndoStep(t *testing.T) {
	f := newUpdateFixture(t)
	versions := recordVersions(f.h)
	before := f.bytes()
	token, err := f.h.beginTurnAs("", &projects.Project{Name: "Example", Path: filepath.Dir(filepath.Dir(f.path))}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(AgentTurnEnv, token)
	defer f.h.EndTurn(token)

	if _, errText := f.call("import_css_variables", map[string]any{"filePath": f.path, "css": siteCSS}); errText != "" {
		t.Fatal(errText)
	}
	f.mustUpdate(op("setOverview", map[string]any{"text": "Compact"}))
	if f.s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth %d, want one step", f.s.WS.UndoDepth())
	}
	if got := versions[f.path]; len(got) != 1 || got[0].reason != history.BeforeAgent || string(got[0].data) != before {
		t.Fatalf("versions %+v", got)
	}
}

func TestReadSkillServesTheDesignSystemFromCodeGuide(t *testing.T) {
	guide := ReadSkill("design-system-from-code.md")
	if !strings.Contains(guide, "import_css_variables") || !strings.Contains(guide, "check_design") {
		t.Fatalf("guide not served: %.80q", guide)
	}
	if !strings.Contains(ReadSkill(""), "design-system-from-code.md") {
		t.Fatal("SKILL.md does not point at the guide")
	}
}
