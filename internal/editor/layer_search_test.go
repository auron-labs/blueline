package editor

import (
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// layerSearchEditor opens an editor whose "Needle Label" text sits two
// frames deep inside a collapsed branch.
func layerSearchEditor(t *testing.T) (*editorApp, *ui.Tester) {
	t.Helper()
	a, cleanup, err := newHarnessFillEditor("../../fixtures", func(doc *pen.Document) {
		outer := &pen.Node{ID: "outer", Type: "frame", Props: map[string]any{"name": "Outer", "x": 0., "y": 0., "width": 400., "height": 300.}}
		doc.AddChild(nil, outer)
		card := &pen.Node{ID: "card", Type: "frame", Props: map[string]any{"name": "Card", "x": 10., "y": 10., "width": 200., "height": 100.}}
		doc.AddChild(outer, card)
		doc.AddChild(card, &pen.Node{ID: "needle", Type: "text", Props: map[string]any{"name": "Needle Label", "content": "Hi", "x": 5., "y": 5.}})
		doc.AddChild(outer, &pen.Node{ID: "other", Type: "rectangle", Props: map[string]any{"name": "Plain", "x": 0., "y": 200., "width": 20., "height": 20.}})
	}, func(s *session) { s.collapsed["outer"] = true })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	tt := ui.NewTester(a.view, 1440, 900)
	return a, tt
}

func typeInLayerSearch(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	if err := tt.Click("Search layers"); err != nil {
		t.Fatal(err)
	}
	for _, r := range text {
		tt.Type(string(r))
		tt.Frame()
	}
}

func TestLayerSearchFindsCollapsedDeepLayersCaseInsensitively(t *testing.T) {
	_, tt := layerSearchEditor(t)
	if tt.HasText("Needle Label") {
		t.Fatal("layer visible before it was searched for")
	}
	typeInLayerSearch(t, tt, "NEEDLE")
	if !tt.HasText("Needle Label") {
		t.Fatalf("collapsed deep layer not found: %v", tt.Texts())
	}
	if !tt.HasText("Card") {
		t.Errorf("result does not name its parent: %v", tt.Texts())
	}
	if tt.HasText("Plain") {
		t.Errorf("non-matching layer listed: %v", tt.Texts())
	}
}

func TestLayerSearchResultSelectsAndClearingRevealsIt(t *testing.T) {
	a, tt := layerSearchEditor(t)
	typeInLayerSearch(t, tt, "needle")
	if err := tt.Click("Select layer Needle Label"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.sess.sel, []string{"outer/card/needle"}) {
		t.Fatalf("selection = %v", a.sess.sel)
	}
	if a.layerQuery != "needle" || !tt.HasText("Needle Label") {
		t.Fatal("search did not stay active after selecting a result")
	}
	if err := tt.Click("Search layers"); err != nil {
		t.Fatal(err)
	}
	for range "needle" {
		tt.Key(0, ui.KeyBackspace)
		tt.Frame()
	}
	tt.Frame()
	if a.layerQuery != "" {
		t.Fatalf("query = %q", a.layerQuery)
	}
	if !tt.HasText("Plain") || !tt.HasText("Needle Label") {
		t.Errorf("tree not restored with the selection revealed: %v", tt.Texts())
	}
	if a.sess.collapsed["outer"] {
		t.Error("ancestor of the selected layer is still collapsed")
	}
}

func TestLayerSearchEscapeClears(t *testing.T) {
	a, tt := layerSearchEditor(t)
	typeInLayerSearch(t, tt, "needle")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.layerQuery != "" {
		t.Fatalf("query after Escape = %q", a.layerQuery)
	}
	if !tt.HasText("Plain") && !tt.HasText("Outer") {
		t.Errorf("tree not restored: %v", tt.Texts())
	}
}

func TestLayerSearchTypingDoesNotTriggerToolShortcuts(t *testing.T) {
	a, tt := layerSearchEditor(t)
	before := a.sess.tool
	tt.ClickAt(800, 700)
	tt.TypeKey(0, ui.KeyR, "r")
	tt.Frame()
	if a.sess.tool == before {
		t.Fatal("control: R on the canvas should switch tools")
	}
	a.sess.tool = before
	if err := tt.Click("Search layers"); err != nil {
		t.Fatal(err)
	}
	for key, text := range map[ui.Key]string{ui.KeyR: "r", ui.KeyV: "v", ui.KeyT: "t"} {
		tt.TypeKey(0, key, text)
		tt.Frame()
	}
	if len(a.layerQuery) != 3 {
		t.Fatalf("query = %q", a.layerQuery)
	}
	if a.sess.tool != before {
		t.Fatalf("typing changed the active tool to %v", a.sess.tool)
	}
}

func TestLayerSearchShowsEmptyState(t *testing.T) {
	_, tt := layerSearchEditor(t)
	typeInLayerSearch(t, tt, "zzz")
	if !tt.HasText("No layers match.") {
		t.Errorf("no empty state: %v", tt.Texts())
	}
}

func TestLayerSearchResultsRebuildOnlyWhenInputsChange(t *testing.T) {
	a, tt := layerSearchEditor(t)
	typeInLayerSearch(t, tt, "needle")
	built := reflect.ValueOf(a.layerSearch.entries).Pointer()
	for range 3 {
		tt.Frame()
	}
	if reflect.ValueOf(a.layerSearch.entries).Pointer() != built {
		t.Fatal("idle frames rebuilt the results")
	}
	a.sess.refresh()
	tt.Frame()
	if reflect.ValueOf(a.layerSearch.entries).Pointer() == built {
		t.Fatal("a document refresh kept stale results")
	}
}
