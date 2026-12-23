package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

// sectionsDoc holds a section around two screens and a screen outside it. The
// section's box is 560×500 at (-40,-80).
const sectionsDoc = `{"version":"1","children":[
 {"id":"one","type":"frame","name":"One","x":0,"y":0,"width":200,"height":300,"fill":"#111111"},
 {"id":"two","type":"frame","name":"Two","x":280,"y":0,"width":200,"height":300,"fill":"#111111"},
 {"id":"loose","type":"frame","name":"Loose","x":900,"y":0,"width":200,"height":300,"fill":"#111111"},
 {"id":"flow","type":"section","name":"Flow","blueline":{"members":["one","two"]}}]}`

func sectionCanvas(t *testing.T) *canvas {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := ble.Parse(strings.NewReader(sectionsDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.panX, s.panY, s.zoom = 100, 100, 1
	s.viewW, s.viewH = 1600, 900
	return s
}

// dragDoc drags from one document point to another through the canvas's
// pointer handlers.
func dragDoc(cv *canvas, from, to ble.Point) {
	a, b := cv.toScreen(from), cv.toScreen(to)
	cv.press(a, ui.InputEvent{Clicks: 1})
	cv.dragMove(ble.Point{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}, ui.InputEvent{})
	cv.dragMove(b, ui.InputEvent{})
	cv.drop(b, ui.InputEvent{})
}

func members(cv *canvas) []string { return cv.Doc.Section("flow").SectionMembers() }

func TestDraggingScreensInAndOutOfASection(t *testing.T) {
	s := sectionCanvas(t)
	before := s.Doc.Section("flow").SectionBox()

	// Out: dropped clear of the section, it leaves, and the section does not
	// follow it.
	dragDoc(s, ble.Point{X: 380, Y: 150}, ble.Point{X: 380, Y: 900})
	if got := members(s); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("members after dragging out = %v", got)
	}
	if got := s.Doc.Section("flow").SectionBox(); got.W != 200+2*ble.SectionPadding || got.H != before.H {
		t.Errorf("section around one screen = %v", got)
	}
	s.WS.Undo()
	if got := members(s); !slices.Equal(got, []string{"one", "two"}) || s.Doc.Section("flow").SectionBox() != before {
		t.Fatalf("one undo did not restore membership and box: %v %v", got, s.Doc.Section("flow").SectionBox())
	}

	// In: its centre dropped inside, it joins and the section grows around it.
	dragDoc(s, ble.Point{X: 1000, Y: 150}, ble.Point{X: 480, Y: 250})
	if got := members(s); !slices.Equal(got, []string{"one", "two", "loose"}) {
		t.Fatalf("members after dragging in = %v", got)
	}
	box, screen := s.Doc.Section("flow").SectionBox(), s.Doc.Find("loose")
	if right := screen.NumOr("x", 0) + 200 + ble.SectionPadding; box.X+box.W != right {
		t.Errorf("section ends at %v, want %v", box.X+box.W, right)
	}
}

func TestDraggingASectionByItsOutlineMovesItsScreens(t *testing.T) {
	s := sectionCanvas(t)
	box := s.Doc.Section("flow").SectionBox()
	dragDoc(s, ble.Point{X: box.X, Y: box.Y + box.H/2}, ble.Point{X: box.X + 100, Y: box.Y + box.H/2 + 50})
	if got := s.Doc.Section("flow").SectionBox(); got.X != box.X+100 || got.Y != box.Y+50 || got.W != box.W {
		t.Errorf("section = %v, want %v moved by (100,50)", got, box)
	}
	if one, two := s.Doc.Find("one"), s.Doc.Find("two"); one.NumOr("x", 0) != 100 || two.NumOr("x", 0) != 380 || two.NumOr("y", 0) != 50 {
		t.Errorf("screens did not move with it: %v %v", one.NumOr("x", 0), two.NumOr("x", 0))
	}
	if !slices.Equal(members(s), []string{"one", "two"}) || s.SelectedSection() == nil {
		t.Errorf("members %v, selection %v", members(s), s.Sel)
	}

	// The interior is bare canvas: a marquee starts there.
	s.WS.Undo()
	dragDoc(s, ble.Point{X: 240, Y: -20}, ble.Point{X: 300, Y: 100})
	if !slices.Equal(s.Sel, []string{"two"}) {
		t.Errorf("marquee inside the section selected %v", s.Sel)
	}
}

func TestSectionToolGroupsTheSelectionAndDeleteKeepsScreens(t *testing.T) {
	s := sectionCanvas(t)
	s.Sel = []string{"two", "loose"}
	s.chooseTool(session.ToolSection)
	added := s.SelectedSection()
	if added == nil || !slices.Equal(added.SectionMembers(), []string{"two", "loose"}) || s.Tool != session.ToolSelect {
		t.Fatalf("selection after the section tool = %v", s.Sel)
	}
	if got := members(s); !slices.Equal(got, []string{"one"}) {
		t.Errorf("a screen stayed in two sections: %v", got)
	}
	s.deleteSelection()
	if len(s.Doc.Sections()) != 1 || s.Doc.Find("two") == nil || s.Doc.Find("loose") == nil {
		t.Error("deleting a section must leave its screens")
	}
	s.WS.Undo()
	s.WS.Undo()
	if len(s.Doc.Sections()) != 1 || !slices.Equal(members(s), []string{"one", "two"}) {
		t.Errorf("undo left %d sections with %v", len(s.Doc.Sections()), members(s))
	}

	// With nothing selected, a click adds an empty section.
	s.Sel = nil
	s.chooseTool(session.ToolSection)
	dragDoc(s, ble.Point{X: 0, Y: 600}, ble.Point{X: 0, Y: 600})
	empty := s.SelectedSection()
	if empty == nil || empty.Str("name") != "Section" || len(empty.SectionMembers()) != 0 || empty.SectionBox().W != ble.SectionDefaultWidth {
		t.Errorf("click with the section tool selected %v", s.Sel)
	}
}

func TestDoubleClickingASectionTitleRenamesIt(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	cv := a.cv
	cv.drawSection(ble.Point{X: 0, Y: 0}, ble.Rect{X: 40, Y: 40, W: 300, H: 200}, false)
	settle(tt)
	title := cv.sectionLabel(cv.SelectedSection()).at
	at := ble.Point{X: float64(title.X) + 4, Y: float64(title.Y) + 4}
	cv.press(at, ui.InputEvent{Clicks: 2})
	cv.drop(at, ui.InputEvent{})
	settle(tt)
	if _, ok := tt.Find("Section title"); !ok {
		t.Fatal("no title field")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Onboarding")
	tt.Key(0, ui.KeyEnter)
	if got := cv.Doc.Sections()[0].Str("name"); got != "Onboarding" {
		t.Errorf("name = %q", got)
	}
	settle(tt)
	if err := tt.Click("Layers"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Select layer Onboarding"); err != nil {
		t.Fatal(err)
	}
	if cv.SelectedSection() == nil {
		t.Errorf("the Layers row selected %v", cv.Sel)
	}
}
