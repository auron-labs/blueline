package editor

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"blueline/internal/projects"
	"blueline/internal/session"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func installedFamily(t *testing.T) string {
	t.Helper()
	for _, f := range ui.FontFamilies() {
		if !f.Registered {
			return f.Name
		}
	}
	t.Skip("no system fonts installed")
	return ""
}

func fontAvailable(family string) bool {
	_, missing := fonts.Missing(family)
	return !missing
}

const missingFontDocument = `{
  "version":"1",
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
	doc, err := ble.Parse(strings.NewReader(strings.Replace(missingFontDocument, "%s", installed, 1)), ".")
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.layout()
	if got, want := s.MissingFonts(), []session.MissingFontUse{{Family: "Nonexistent Sans", NodeIDs: []string{"literal", "again"}}}; !slices.EqualFunc(got, want, equalFontUse) {
		t.Errorf("light: got %+v want %+v", got, want)
	}

	doc.ThemeOverride = ble.Theme{"mode": "Dark"}
	s.InvalidateLayout()
	s.layout()
	want := []session.MissingFontUse{
		{Family: "Nonexistent Mono", NodeIDs: []string{"bound"}},
		{Family: "Nonexistent Sans", NodeIDs: []string{"literal", "again"}},
	}
	if !slices.EqualFunc(s.MissingFonts(), want, equalFontUse) {
		t.Errorf("dark: got %+v want %+v", s.MissingFonts(), want)
	}

	if err := s.SelectByID([]string{"literal", "again"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Sel, []string{"literal", "again"}) {
		t.Errorf("selected %v", s.Sel)
	}
}

func equalFontUse(a, b session.MissingFontUse) bool {
	return a.Family == b.Family && slices.Equal(a.NodeIDs, b.NodeIDs)
}

func TestProjectTabMarksDesignsWithMissingFonts(t *testing.T) {
	installed := installedFamily(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".blueline"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, family string) {
		doc := `{"version":"1","children":[{"id":"t","type":"text","content":"x","fontFamily":"` + family + `"}]}`
		if err := os.WriteFile(filepath.Join(root, ".blueline", name), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("good.ble", installed)
	write("bad.ble", "Nonexistent Sans")
	project := projects.Project{Name: "P", Path: root}
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{cv: newCanvas(ble.NewDocument()), doc: &harnessDocument{}, nav: editorNavigation{
		projects: []projects.Project{project}, projectsLoaded: true, current: &project, designs: designs,
	}}
	tt := newTester(func() {
		applyAppearance()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { a.projectPanel() })
	}, 320, 700)
	notice := "Missing fonts: Nonexistent Sans. Used by 1 design; fallbacks are shown instead."
	if !tt.HasText(notice) {
		t.Fatalf("no notice in %v", tt.Texts())
	}
	if err := tt.Click("Dismiss missing fonts notice"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText(notice) {
		t.Fatal("the notice stayed after it was dismissed")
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
