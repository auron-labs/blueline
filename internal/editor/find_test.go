//go:build harness

package editor

import (
	"blueline/internal/ble"
	"slices"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestMatchRanges(t *testing.T) {
	cases := []struct {
		name, text, query string
		opts              findOptions
		want              [][2]int
	}{
		{name: "any case", text: "Failed, failed", query: "FAILED", want: [][2]int{{0, 6}, {8, 14}}},
		{name: "match case", text: "Failed, failed", query: "failed", opts: findOptions{matchCase: true}, want: [][2]int{{8, 14}}},
		{name: "runes, not bytes", text: "Ünïcode ünïcode", query: "ünï", want: [][2]int{{0, 3}, {8, 11}}},
		{name: "no overlaps", text: "aaaa", query: "aa", want: [][2]int{{0, 2}, {2, 4}}},
		{name: "whole word", text: "run runs rerun run_1 (run)", query: "run", opts: findOptions{wholeWord: true}, want: [][2]int{{0, 3}, {22, 25}}},
		{name: "whole word of punctuation", text: "PR#41 #412", query: "#41", opts: findOptions{wholeWord: true}, want: [][2]int{{2, 5}}},
		{name: "empty query", text: "anything", query: ""},
	}
	for _, c := range cases {
		if got := matchRanges(c.text, c.query, c.opts); !slices.Equal(got, c.want) {
			t.Errorf("%s: matchRanges(%q, %q) = %v, want %v", c.name, c.text, c.query, got, c.want)
		}
	}
}

// findEditor opens an editor on two screens side by side, the second far out
// of view, holding "Failed" in a plain layer, inside a component instance and
// in a hidden layer.
func findEditor(t *testing.T) (*editorApp, *ui.Tester) {
	t.Helper()
	a, cleanup, err := newHarnessFillEditor("../../fixtures", func(doc *ble.Document) {
		add := func(parent *ble.Node, id, kind string, props map[string]any) *ble.Node {
			n := ble.NewNode(id, kind, props)
			doc.AddChild(parent, n)
			return n
		}
		screen := func(id, name string, x float64) *ble.Node {
			return add(nil, id, "frame", map[string]any{"name": name, "layout": "none", "x": x, "y": 0., "width": 220., "height": 300.})
		}
		text := func(parent *ble.Node, id, content string, y float64) {
			add(parent, id, "text", map[string]any{"name": id, "content": content, "x": 10., "y": y, "fontSize": 12.})
		}
		// The later screen comes first in the design: reading order decides.
		runs := screen("runs", "Runs", 3000)
		home := screen("home", "Home", 0)
		text(home, "subtitle", "Failed at 14:22", 10)
		add(home, "hidden", "text", map[string]any{"content": "Failed", "x": 10., "y": 40., "enabled": false})
		badge := add(nil, "badge", "frame", map[string]any{"layout": "none", "x": 0., "y": 900., "width": 60., "height": 20., "reusable": true, "enabled": false})
		text(badge, "label", "Failed", 0)
		add(runs, "status", "ref", map[string]any{"ref": "badge", "x": 10., "y": 20., "enabled": true})
	}, func(cv *canvas) { cv.zoom, cv.panX, cv.panY, cv.fitPending = 1, 80, 80, false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	tt := newTester(a.view, 1440, 900)
	tt.Frame()
	a.canvasEl.Focus()
	settle(tt)
	return a, tt
}

func matchPaths(cv *canvas) []string {
	matches := cv.findMatches()
	paths := make([]string, len(matches))
	for i, m := range matches {
		paths[i] = m.layer.Path()
	}
	return paths
}

func TestFindStepsThroughVisibleTextScreenByScreenAndEscSelects(t *testing.T) {
	a, tt := findEditor(t)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("failed")
	settle(tt)
	if got, want := matchPaths(a.cv), []string{"home/subtitle", "runs/status/label"}; !slices.Equal(got, want) {
		t.Fatalf("matches = %v, want %v", got, want)
	}
	if !tt.HasText("1 of 2") || a.cv.panX != 80 || a.cv.zoom != 1 || len(a.cv.Sel) != 0 {
		t.Fatalf("typing: texts %v, pan %v, zoom %v, selection %v", tt.Texts(), a.cv.panX, a.cv.zoom, a.cv.Sel)
	}

	tt.KeyPress(0, ui.KeyEnter)
	settle(tt)
	// The second screen is 3000 units right of the first, so the canvas pans.
	if !tt.HasText("2 of 2") || a.cv.panX > -2000 || a.cv.zoom != 1 {
		t.Fatalf("Enter: texts %v, pan %v, zoom %v", tt.Texts(), a.cv.panX, a.cv.zoom)
	}
	panned := a.cv.panX
	tt.KeyPress(ui.Shift, ui.KeyEnter)
	settle(tt)
	if !tt.HasText("1 of 2") || a.cv.panX == panned {
		t.Fatalf("Shift+Enter: texts %v, pan %v", tt.Texts(), a.cv.panX)
	}

	tt.KeyPress(0, ui.KeyEscape)
	settle(tt)
	if a.cv.find.open || !slices.Equal(a.cv.Sel, []string{"home/subtitle"}) {
		t.Fatalf("Escape: open %v, selection %v", a.cv.find.open, a.cv.Sel)
	}
}

func TestFindSelectsAllMatchedLayers(t *testing.T) {
	a, tt := findEditor(t)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("a")
	settle(tt)
	click(t, tt, "List matches")
	settle(tt)
	// "a" is twice in the subtitle, which is still one layer.
	click(t, tt, "Select all 2")
	settle(tt)
	if want := []string{"home/subtitle", "runs/status/label"}; !slices.Equal(a.cv.Sel, want) {
		t.Fatalf("selection = %v, want %v", a.cv.Sel, want)
	}
	a.cv.Sel = nil
	tt.KeyPress(ui.Alt, ui.KeyEnter)
	settle(tt)
	if len(a.cv.Sel) != 2 {
		t.Fatalf("Alt+Enter selection = %v", a.cv.Sel)
	}
}

func TestFindFollowsEditsAndKeepsTheMatchShown(t *testing.T) {
	a, tt := findEditor(t)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("failed")
	settle(tt)
	tt.KeyPress(0, ui.KeyEnter)
	settle(tt)
	pan := a.cv.panX
	edit := func(content string) {
		t.Helper()
		if err := a.cv.WS.EditSimple("Edit text", func(d *ble.Document) { d.Find("subtitle").Set("content", content) }); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	edit("Failed, failed")
	if !tt.HasText("3 of 3") || a.cv.panX != pan {
		t.Fatalf("after an edit: texts %v, pan %v want %v", tt.Texts(), a.cv.panX, pan)
	}
	edit("Passed")
	if !tt.HasText("1 of 1") {
		t.Fatalf("after removing matches: %v", tt.Texts())
	}
	a.cv.WS.Undo()
	settle(tt)
	if got := matchPaths(a.cv); len(got) != 3 {
		t.Fatalf("after undo: matches = %v", got)
	}
}

func TestFindKeyWhileOpenSelectsTheQueryFromElsewhere(t *testing.T) {
	a, tt := findEditor(t)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("zzz")
	settle(tt)
	a.canvasEl.Focus()
	settle(tt)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("14")
	settle(tt)
	if a.cv.find.query != "14" {
		t.Fatalf("query = %q, want the old one replaced", a.cv.find.query)
	}
}

func TestFindPrefillsTheTextSelectedInALayer(t *testing.T) {
	a, tt := findEditor(t)
	// Find is already open on another search.
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("zzz")
	settle(tt)
	a.canvasEl.Focus()
	a.cv.startTextEdit(a.cv.FindPath("home/subtitle"))
	settle(tt)
	a.cv.textEdit.area.SetTextSelection(0, 6)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	if a.cv.textEdit.active() || a.cv.find.query != "Failed" || !tt.HasText("1 of 2") {
		t.Fatalf("editing %v, query %q, texts %v", a.cv.textEdit.active(), a.cv.find.query, tt.Texts())
	}
	// The prefilled query is selected, so typing replaces it.
	tt.Type("14")
	settle(tt)
	if a.cv.find.query != "14" {
		t.Fatalf("query = %q after typing over the prefill", a.cv.find.query)
	}
}

func TestFindStaysShutWhereNoCanvasShows(t *testing.T) {
	a, _ := findEditor(t)
	// Restored at once: a view shown from here would need a real browser.
	a.browser.open = true
	a.findInView()
	a.browser.open = false
	if a.cv.find.open {
		t.Fatal("find opened under the browser")
	}
}

func TestFindKeysFollowTheCommand(t *testing.T) {
	find := commandByID("find")
	keys := find.keys
	t.Cleanup(func() { find.keys = keys })
	// A command left with no key must not take the find bar down with it.
	find.keys = nil
	a, tt := findEditor(t)
	tt.KeyPress(ui.Cmd, ui.KeyF)
	settle(tt)
	if a.cv.find.open {
		t.Fatal("Cmd+F opened find with no key bound")
	}
	a.findInView()
	settle(tt)
	if !a.cv.find.open {
		t.Fatal("find did not open from its command")
	}
}
