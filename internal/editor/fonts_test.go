package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// installedFamily returns a family the text engine lists, or skips.
func installedFamily(t *testing.T) string {
	t.Helper()
	families := ui.FontFamilies()
	if len(families) == 0 {
		t.Skip("no fonts installed")
	}
	return families[0].Name
}

func TestFontAvailability(t *testing.T) {
	installed := installedFamily(t)
	for _, family := range []string{installed, strings.ToUpper(installed), " " + installed + " ", "sans-serif", "system-ui", "monospace", ""} {
		if !fontAvailable(family) {
			t.Errorf("%q reported missing", family)
		}
	}
	if fontAvailable("Nonexistent Sans") {
		t.Error("a made-up family reported installed")
	}
}

func TestMissingFontNamesTheRequestedFamilyAndFallback(t *testing.T) {
	installed := installedFamily(t)
	cases := []struct {
		value, family, fallback string
		missing                 bool
	}{
		{value: installed},
		{value: ""},
		{value: "Nonexistent Sans", family: "Nonexistent Sans", fallback: "the system font", missing: true},
		{value: `"Nonexistent Sans", sans-serif`, family: "Nonexistent Sans", fallback: "the system font", missing: true},
		{value: "Nonexistent Sans, " + installed, family: "Nonexistent Sans", fallback: installed, missing: true},
		{value: installed + ", Nonexistent Sans"},
	}
	for _, tc := range cases {
		family, missing := missingFont(tc.value)
		if family != tc.family || missing != tc.missing {
			t.Errorf("%q: got %q missing=%v", tc.value, family, missing)
		}
		if missing && fontFallbackName(tc.value) != tc.fallback {
			t.Errorf("%q: fallback %q, want %q", tc.value, fontFallbackName(tc.value), tc.fallback)
		}
	}
}

const missingFontDocument = `{
  "version": "2.22",
  "themes": {"mode": ["Light", "Dark"]},
  "variables": {
    "font.body": {"type": "string", "value": [
      {"value": "%s", "theme": {"mode": "Light"}},
      {"value": "Nonexistent Mono", "theme": {"mode": "Dark"}}
    ]}
  },
  "children": [
    {"id": "bound", "type": "text", "content": "A", "fontFamily": "$font.body"},
    {"id": "literal", "type": "text", "content": "B", "fontFamily": "Nonexistent Sans"},
    {"id": "again", "type": "text", "content": "C", "fontFamily": "nonexistent sans, serif"},
    {"id": "plain", "type": "text", "content": "D"}
  ]
}`

func TestSessionListsMissingFontsPerMode(t *testing.T) {
	installed := installedFamily(t)
	doc, err := pen.Parse(strings.NewReader(strings.Replace(missingFontDocument, "%s", installed, 1)), ".")
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	if got, want := s.missingFonts, []missingFontUse{{Family: "Nonexistent Sans", NodeIDs: []string{"literal", "again"}}}; !slices.EqualFunc(got, want, equalFontUse) {
		t.Errorf("light: got %+v want %+v", got, want)
	}

	doc.ThemeOverride = pen.Theme{"mode": "Dark"}
	s.refresh()
	want := []missingFontUse{
		{Family: "Nonexistent Mono", NodeIDs: []string{"bound"}},
		{Family: "Nonexistent Sans", NodeIDs: []string{"literal", "again"}},
	}
	if !slices.EqualFunc(s.missingFonts, want, equalFontUse) {
		t.Errorf("dark: got %+v want %+v", s.missingFonts, want)
	}

	s.selectNodes([]string{"literal", "again"})
	if !slices.Equal(s.sel, []string{"literal", "again"}) {
		t.Errorf("selected %v", s.sel)
	}
}

func equalFontUse(a, b missingFontUse) bool {
	return a.Family == b.Family && slices.Equal(a.NodeIDs, b.NodeIDs)
}

func TestDashboardMarksDesignsWithMissingFonts(t *testing.T) {
	installed := installedFamily(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".pen"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, family string) {
		doc := `{"version":"2.22","children":[{"id":"t","type":"text","content":"x","fontFamily":"` + family + `"}]}`
		if err := os.WriteFile(filepath.Join(root, ".pen", name), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("good.pen", installed)
	write("bad.pen", "Nonexistent Sans")
	project := projects.Project{Name: "P", Path: root}
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{grid: true, thumbs: map[string]*docThumb{}, projects: []projects.Project{project}, projectIndex: 0, designs: designs}
	tt := ui.NewTester(d.projectsView, 1440, 900)
	if !tt.HasText("Missing fonts: Nonexistent Sans") {
		t.Errorf("no marker in %v", tt.Texts())
	}
	count := 0
	for _, text := range tt.Texts() {
		if strings.HasPrefix(text, "Missing fonts") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d markers, want only the bad design's", count)
	}
}

func TestMissingFontsSummaryCountsAffectedDesignsOnce(t *testing.T) {
	designs := []projects.Design{
		{Fonts: []string{"NoSuchFontA", "NoSuchFontB"}},
		{Fonts: []string{"nosuchfonta"}},
		{},
	}
	families, affected := missingFontsSummary(designs)
	if len(families) != 2 || affected != 2 {
		t.Fatalf("summary = %v, %d; want 2 families over 2 designs", families, affected)
	}
}
