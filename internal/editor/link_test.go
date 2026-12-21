package editor

import (
	"blueline/internal/ble"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// linkedScreens has a home screen with an instance of a button linked to
// settings and one linked by the component to help, a settings screen with a
// layer that goes back, and a help screen.
const linkedScreens = `{"version":"1","children":[
	{"id":"home","type":"frame","name":"Home","x":0,"y":0,"width":400,"height":400,"layout":"none","children":[
		{"id":"open","type":"ref","ref":"button","x":0,"y":0,"blueline":{"link":{"to":"settings"}}},
		{"id":"assist","type":"ref","ref":"button","x":0,"y":200}]},
	{"id":"settings","type":"frame","name":"Settings","x":500,"y":0,"width":400,"height":400,"layout":"none","children":[
		{"id":"close","type":"rectangle","x":0,"y":0,"width":200,"height":100,"blueline":{"link":{"back":true}}}]},
	{"id":"help","type":"frame","name":"Help","x":1000,"y":0,"width":400,"height":400,"layout":"none","children":[]},
	{"id":"button","type":"frame","reusable":true,"name":"Button","x":0,"y":600,"width":200,"height":100,"layout":"none","blueline":{"link":{"to":"help"}},"children":[
		{"id":"label","type":"rectangle","x":20,"y":20,"width":160,"height":60}]}]}`

func linkedTester(t *testing.T) (*editorApp, *ui.Tester) {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(linkedScreens), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{cv: newCanvas(doc)}
	tt := newTester(func() { a.view() }, 1440, 900)
	settle(tt)
	return a, tt
}

// onSlide is where a point of the presented slide, from its top left, is in
// the window: the slide is centred and fills nine tenths of the canvas.
func onSlide(t *testing.T, tt *ui.Tester, x, y float32) ui.Point {
	t.Helper()
	r, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	side := min(r.W, r.H) * .9
	return ui.Point{X: r.X + (r.W-side)/2 + x*side/400, Y: r.Y + (r.H-side)/2 + y*side/400}
}

func TestPresentFollowsLinks(t *testing.T) {
	a, tt := linkedTester(t)
	a.cv.Sel = []string{"home"}
	a.cv.startPresent()
	settle(tt)
	shows := func(when, id string) {
		t.Helper()
		if e := a.cv.presentSlide(); e == nil || e.Node.ID != id {
			t.Fatalf("%s: presenting %v, want %s", when, e, id)
		}
	}
	clickSlide := func(x, y float32) {
		t.Helper()
		tt.ClickAt(onSlide(t, tt, x, y))
		settle(tt)
	}

	tt.MoveTo(onSlide(t, tt, 300, 50))
	settle(tt)
	if tt.Cursor() == style.CursorPointer {
		t.Fatal("the pointer shows a link beside the button")
	}
	clickSlide(300, 50)
	shows("a click beside the buttons", "home")
	tt.MoveTo(onSlide(t, tt, 100, 50))
	settle(tt)
	if tt.Cursor() != style.CursorPointer {
		t.Fatal("the pointer does not show the link under it")
	}

	clickSlide(100, 50) // the label inside the instance
	shows("the instance's own link", "settings")
	clickSlide(100, 50)
	shows("a link back", "home")
	clickSlide(100, 250)
	shows("the component's link", "help")
	tt.Key(0, ui.KeyBackspace)
	shows("Backspace", "home")
	tt.Key(0, ui.KeyBackspace)
	shows("Backspace on the first screen", "home")
	tt.Key(0, ui.KeySpace)
	shows("Space", "settings")
}

func TestPressesWhilePresentingLeaveTheDesignAlone(t *testing.T) {
	a, tt := linkedTester(t)
	a.cv.Sel = []string{"home"}
	a.cv.startPresent()
	settle(tt)
	a.cv.zoom, a.cv.panX, a.cv.panY = 1, 0, 0 // the hidden screen lies under the pointer
	r, _ := tt.Find("Design canvas")
	from, to := ui.Point{X: r.X + 300, Y: r.Y + 150}, ui.Point{X: r.X + 380, Y: r.Y + 220}

	tt.Drag(from, to)
	settle(tt)
	tt.RightClickAt(from)
	settle(tt)

	if x := a.cv.Doc.Find("home").NumOr("x", -1); x != 0 {
		t.Fatalf("dragging over the slide moved the screen behind it to %v", x)
	}
	if !slices.Equal(a.cv.Sel, []string{"home"}) || a.canvasMenu.open {
		t.Fatalf("selection = %v, menu open = %v", a.cv.Sel, a.canvasMenu.open)
	}
}

func TestLinkingALayerFromTheInspector(t *testing.T) {
	a, tt := linkedTester(t)
	link := func(path string) (ble.Link, bool) { return a.cv.FindPath(path).Node.Link() }
	choose := func(path, frame string) {
		t.Helper()
		a.cv.Sel = []string{path}
		settle(tt)
		click(t, tt, "Link to")
		click(t, tt, frame)
	}

	a.cv.Sel = []string{"home/open/label"}
	settle(tt)
	click(t, tt, "Add link")
	click(t, tt, "Settings")
	if got, _ := link("home/open/label"); got != (ble.Link{To: "settings"}) {
		t.Fatalf("a layer inside an instance links to %+v", got)
	}
	if _, linked := link("home/assist/label"); linked {
		t.Fatal("linking a layer of one instance linked the other's")
	}
	choose("home/assist", "None")
	if got, linked := link("home/assist"); linked {
		t.Fatalf("the instance kept its component's link %+v", got)
	}
	choose("settings/close", "None")
	if a.cv.Doc.Find("close").Value("blueline") != nil {
		t.Fatalf("unlinking left %v", a.cv.Doc.Find("close").Value("blueline"))
	}
	a.cv.WS.Undo()
	if got, _ := link("settings/close"); !got.Back {
		t.Fatal("undo did not restore the link")
	}
}
