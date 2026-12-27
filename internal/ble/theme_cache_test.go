package ble

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const themedDoc = `{"version":"1",
 "themes":{"mode":["Light","Dark"]},
 "variables":{"box":{"type":"number","value":[{"value":40},{"value":90,"theme":{"mode":"Dark"}}]}},
 "children":[
  {"id":"light","type":"frame","layout":"vertical","children":[
    {"id":"sq","type":"rectangle","width":"$box","height":"$box"}]},
  {"id":"dark","type":"frame","layout":"vertical","theme":{"mode":"Dark"},"children":[
    {"id":"inner","type":"frame","layout":"vertical","children":[
      {"id":"sq2","type":"rectangle","width":"$box","height":"$box"}]}]}]}`

func parseThemed(t *testing.T, src string) *Document {
	t.Helper()
	d, err := Parse(strings.NewReader(src), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func sizeOf(d *Document, id string) Rect {
	laid := d.Layout(EstimateMeasurer{})
	boxes, roots := laid.Boxes, laid.Roots
	var found Rect
	var walk func(*Expanded)
	walk = func(e *Expanded) {
		if e.Node.ID == id {
			found = boxes.At(e)
		}
		for _, c := range e.Children {
			walk(c)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return found
}

func TestThemeCacheMatchesThemeAtEverywhere(t *testing.T) {
	d := parseThemed(t, themedDoc)
	roots := d.Layout(EstimateMeasurer{}).Roots
	cache := d.NewThemeCache()
	var walk func(*Expanded)
	walk = func(e *Expanded) {
		if got, want := cache.At(e), d.ThemeAt(e); !maps.Equal(got, want) {
			t.Errorf("%s: cache theme %v, ThemeAt %v", e.Node.ID, got, want)
		}
		for _, c := range e.Children {
			walk(c)
		}
	}
	for _, r := range roots {
		walk(r)
	}
}

func TestLayoutFollowsThemeSelectionAndTokenEdits(t *testing.T) {
	d := parseThemed(t, themedDoc)
	if got := sizeOf(d, "sq").W; got != 40 {
		t.Fatalf("light square = %g, want 40", got)
	}
	if got := sizeOf(d, "sq2").W; got != 90 {
		t.Fatalf("square inside a Dark frame = %g, want 90", got)
	}

	d.ThemeOverride = Theme{"mode": "Dark"}
	if got := sizeOf(d, "sq").W; got != 90 {
		t.Fatalf("after switching to Dark, square = %g, want 90", got)
	}

	ws := NewWorkspace(d)
	d.ThemeOverride = nil
	if err := ws.Edit("token", func(d *Document) error {
		d.Variables["box"].Value = []any{
			map[string]any{"value": 12.0},
			map[string]any{"value": 70.0, "theme": map[string]any{"mode": "Dark"}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if light, dark := sizeOf(d, "sq").W, sizeOf(d, "sq2").W; light != 12 || dark != 70 {
		t.Fatalf("after editing the token, light %g dark %g, want 12 and 70", light, dark)
	}
	if !ws.Undo() {
		t.Fatal("undo failed")
	}
	if light, dark := sizeOf(d, "sq").W, sizeOf(d, "sq2").W; light != 40 || dark != 90 {
		t.Fatalf("after undo, light %g dark %g, want 40 and 90", light, dark)
	}
}

func TestLibraryTokenFallsBackToTheLibrarysOwnDefaultTheme(t *testing.T) {
	dir := t.TempDir()
	lib := `{"version":"1","themes":{"mode":["Light","Dark"]},
	 "variables":{"size":{"type":"number","value":[{"value":10},{"value":30,"theme":{"mode":"Dark"}}]}},
	 "children":[]}`
	if err := os.WriteFile(filepath.Join(dir, "kit.lib.ble"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Parse(strings.NewReader(`{"version":"1","imports":{"kit":"kit.lib.ble"},"children":[
	 {"id":"sq","type":"rectangle","width":"$kit:size","height":"$kit:size"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := sizeOf(d, "sq").W; got != 10 {
		t.Fatalf("library default mode = %g, want 10", got)
	}
	d.Library("kit").ThemeOverride = Theme{"mode": "Dark"}
	if got := sizeOf(d, "sq").W; got != 30 {
		t.Fatalf("library override to Dark = %g, want 30", got)
	}
	d.ThemeOverride = Theme{"mode": "Light"}
	if got := sizeOf(d, "sq").W; got != 10 {
		t.Fatalf("consumer theme wins over the library default = %g, want 10", got)
	}
}

func TestFrameThemeChangesOnlyTheViewOfItsFrame(t *testing.T) {
	d := parseThemed(t, themedDoc)
	ws := NewWorkspace(d)
	saved, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string, light, dark float64) {
		t.Helper()
		for id, want := range map[string]float64{"sq": light, "sq2": dark} {
			resolved, _ := d.EvalNum(d.Find(id), "width", d.NodeTheme(d.Find(id)))
			if laid := sizeOf(d, id).W; laid != want || resolved != want {
				t.Errorf("%s: %s laid out %g, resolved %g, want %g", when, id, laid, resolved, want)
			}
		}
	}

	d.SetFrameTheme("light", Theme{"mode": "Dark"})
	check("light frame shown dark", 90, 90)
	// It wins over the theme the frame saves.
	d.SetFrameTheme("dark", Theme{"mode": "Light"})
	check("dark frame shown light", 90, 40)

	after, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, after) || ws.Dirty || ws.UndoLabel() != "" {
		t.Errorf("a frame theme changed the design: dirty %v, undo %q", ws.Dirty, ws.UndoLabel())
	}

	d.SetFrameTheme("light", nil)
	d.SetFrameTheme("dark", nil)
	check("after reset", 40, 90)
}
