package editor

import (
	"bytes"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/goregular"
)

const fontTextNode = "title"

// fontPickerEditor opens an editor with one selected text layer whose
// fontFamily is family.
func fontPickerEditor(t *testing.T, family string, build ...func(doc *mqt.Document)) *editorApp {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	a, cleanup, err := newHarnessFillEditor("../../fixtures", func(doc *mqt.Document) {
		for _, b := range build {
			b(doc)
		}
		doc.AddChild(nil, &mqt.Node{ID: fontTextNode, Type: "text", Props: map[string]any{
			"content": "Hello", "fontFamily": family, "fontSize": 20., "x": 20., "y": 20.,
		}})
	}, func(s *canvas) { s.Sel = []string{fontTextNode} })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	a.cv.showLayers = false
	return a
}

func openFontPicker(t *testing.T, a *editorApp) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(a.view, 1440, 1600)
	if err := tt.Click("Choose font"); err != nil {
		t.Fatal(err)
	}
	return tt
}

func TestFontPickerSearchNarrowsWhileTyping(t *testing.T) {
	installed := installedFamily(t)
	other := ""
	for _, f := range ui.FontFamilies() {
		if !f.Registered && !strings.Contains(strings.ToLower(f.Name), strings.ToLower(installed)) {
			other = f.Name
			break
		}
	}
	if other == "" {
		t.Skip("one installed family")
	}
	a := fontPickerEditor(t, "sans-serif")
	tt := openFontPicker(t, a)
	if err := tt.Click("Search fonts"); err != nil {
		t.Fatal(err)
	}
	for _, r := range strings.ToLower(installed) {
		tt.Type(string(r))
		tt.Frame()
	}
	if !tt.HasText(installed) {
		t.Errorf("%q missing after typing its name: %v", installed, tt.Texts())
	}
	if tt.HasText(other) {
		t.Errorf("%q still listed for query %q", other, a.fontPicker.query)
	}
	tt.Type("~")
	tt.Frame()
	if !tt.HasText("No fonts match.") {
		t.Errorf("no empty state in %v", tt.Texts())
	}
}

func TestFontPickerChoiceIsOneUndoStep(t *testing.T) {
	installed := installedFamily(t)
	a := fontPickerEditor(t, "Nonexistent Sans")
	tt := openFontPicker(t, a)
	undo := a.cv.WS.UndoDepth()
	if err := tt.Click(installed); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.Doc.Find(fontTextNode).Props["fontFamily"]; got != installed {
		t.Errorf("fontFamily = %v, want %q", got, installed)
	}
	if got := a.cv.WS.UndoDepth() - undo; got != 1 {
		t.Errorf("choosing added %d undo steps", got)
	}
	if a.fontPicker.open {
		t.Error("picker stayed open")
	}
}

func TestMissingFontOffersTheReplacementPicker(t *testing.T) {
	a := fontPickerEditor(t, "Nonexistent Sans")
	tt := ui.NewTester(a.view, 1440, 1600)
	if err := tt.Click("Replace Nonexistent Sans"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Search fonts") {
		t.Errorf("picker did not open: %v", tt.Texts())
	}
}

func TestBoundFontOffersNoPickerUntilUnlinked(t *testing.T) {
	a := fontPickerEditor(t, "$font.body", func(doc *mqt.Document) {
		doc.Variables = map[string]*mqt.Variable{"font.body": {Type: "string", Value: "Nonexistent Sans"}}
	})
	tt := ui.NewTester(a.view, 1440, 1600)
	if err := tt.Click("Choose font"); err == nil {
		t.Fatal("a bound font offered the picker")
	}
	if !tt.HasText("$font.body") {
		t.Fatalf("no bound display in %v", tt.Texts())
	}
	if err := tt.Click("Unlink Font"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Choose font"); err != nil {
		t.Errorf("no picker after unlinking: %v", err)
	}
}

func TestAddedFontSurvivesReopeningTheDocument(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "Go-Regular.ttf")
	if err := os.WriteFile(src, goregular.TTF, 0o644); err != nil {
		t.Fatal(err)
	}
	doc := mqt.NewDocument()
	doc.SetDir(dir)
	s := newCanvas(doc)
	family, err := s.AddFontFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !fontAvailable(family) {
		t.Errorf("%q not available after adding", family)
	}
	copied, err := os.ReadFile(filepath.Join(dir, "fonts", "Go-Regular.ttf"))
	if err != nil || !bytes.Equal(copied, goregular.TTF) {
		t.Fatalf("font file not beside the document: %v", err)
	}
	if _, err := s.AddFontFile(filepath.Join(dir, "notes.txt")); err == nil {
		t.Error("accepted a non-font file")
	}

	var saved bytes.Buffer
	if err := doc.Write(&saved); err != nil {
		t.Fatal(err)
	}
	reopened, err := mqt.Parse(&saved, dir)
	if err != nil {
		t.Fatal(err)
	}
	s2 := newCanvas(reopened)
	if got := s2.DocumentFontFamilies(); !slices.Equal(got, []string{family}) {
		t.Errorf("reopened document fonts = %v, want [%s]", got, family)
	}
	if !slices.Contains(fontChoiceNames(s2.pickableFonts("")), family) {
		t.Error("document font missing from the picker")
	}

	other := newCanvas(mqt.NewDocument())
	if slices.Contains(fontChoiceNames(other.pickableFonts("")), family) {
		t.Error("another document lists this document's font")
	}

	s.WS.Undo()
	if got := s.DocumentFontFamilies(); len(got) != 0 {
		t.Errorf("fonts after undoing the import: %v", got)
	}
}

func fontChoiceNames(choices []fontChoice) []string {
	names := make([]string, len(choices))
	for i, c := range choices {
		names[i] = c.Name
	}
	return names
}

func TestFontsOutsideTheDocumentFolderAreNotLoaded(t *testing.T) {
	dir := t.TempDir()
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[],"maquette":{"schemaVersion":1,"fonts":["../elsewhere.ttf"]}}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	if len(s.DocumentFontFamilies()) != 0 || s.Status == "" {
		t.Fatalf("families = %v, status = %q", s.DocumentFontFamilies(), s.Status)
	}
}
