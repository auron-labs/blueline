package editor

import (
	"blueline/internal/ble"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// A pan or an edit paints only part of the scene again; the window must look
// exactly as it does when the whole scene is painted afresh.
func TestPartialScenePaintMatchesFullPaint(t *testing.T) {
	a := newBenchEditor(t)
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	check := func(step string) {
		t.Helper()
		matchesFullPaint(t, a, tt, step)
	}
	move := func(path string, dx float64) {
		t.Helper()
		e := a.cv.FindPath(path)
		if err := a.cv.WS.EditSimple("Move", func(*ble.Document) { a.cv.setProp(e, "x", e.Node.NumOr("x", 0)+dx) }); err != nil {
			t.Fatal(err)
		}
	}

	// A frame painted again at the same time is a repaint, which paints
	// everything; time moves on between frames as on a display.
	frame := func() { tt.Advance(16 * time.Millisecond) }
	frame()
	tt.Wheel(pt(800, 400), 0, 10, false, 0)
	check("a pan down")
	frame()
	tt.Wheel(pt(800, 400), 7, -3, false, 0)
	frame()
	tt.Wheel(pt(800, 400), -2, 5, false, 0)
	check("diagonal pans")
	frame()
	move("s3", 300)
	settle(tt)
	check("moving a screen")
	frame()
	move("s5", -120)
	tt.Wheel(pt(800, 400), 4, 9, false, 0)
	check("an edit and a pan in one frame")
}

// matchesFullPaint fails unless the partial paint on screen is pixel for pixel
// what painting the whole scene afresh gives.
func matchesFullPaint(t *testing.T, a *editorApp, tt *ui.Tester, step string) {
	t.Helper()
	if a.cv.scene.spare == nil {
		t.Fatalf("after %s, the whole scene was painted again", step)
	}
	got := image.NewRGBA(tt.Image().Bounds())
	copy(got.Pix, tt.Image().Pix)
	a.cv.scene = sceneCache{}
	settle(tt)
	want := tt.Image()
	for i := 0; i < len(got.Pix); i += 4 {
		if string(got.Pix[i:i+4]) != string(want.Pix[i:i+4]) {
			w := got.Bounds().Dx()
			t.Fatalf("after %s, pixel (%d, %d) is %v; a full paint gives %v", step, i/4%w, i/4/w, got.Pix[i:i+4], want.Pix[i:i+4])
		}
	}
}

// Zoomed in until only part of a shadowed shape shows, a pan must not change
// how the shadow looks.
func TestZoomedShadowDoesNotDependOnWhatIsVisible(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":800,"height":700,"fill":"#FFFFFF","children":[
	  {"id":"g","type":"group","x":100,"y":100,"width":500,"height":400,
	   "effect":{"type":"shadow","offset":{"x":14,"y":14},"blur":0,"color":"#CC0000"},"children":[
	    {"id":"e","type":"ellipse","x":0,"y":0,"width":300,"height":250,"fill":"#F4A53C"},
	    {"id":"e2","type":"ellipse","x":200,"y":150,"width":300,"height":250,"fill":"#3B82F6"}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &stubDocument{}, cv: newCanvas(doc)}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	// Part of the group and its shadow, at 5x.
	a.cv.zoom, a.cv.panX, a.cv.panY, a.cv.scene = 5, -1550, -770, sceneCache{}
	tt.Advance(16 * time.Millisecond)
	settle(tt)
	tt.Advance(16 * time.Millisecond)
	tt.Wheel(pt(700, 450), 90, 0, false, 0)
	matchesFullPaint(t, a, tt, "a zoomed pan")
}

// Grain is laid out from its layer, so a repaint of part of a zoomed view
// matches a full one, whether the layer clips it or masks it.
func TestZoomedNoiseDoesNotDependOnWhatIsVisible(t *testing.T) {
	const noise = `"effect":{"type":"noise","size":1.5,"color":"#000000"}`
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":800,"height":700,"fill":"#FFFFFF","children":[
	  {"id":"g","type":"group","x":100,"y":100,"width":500,"height":400,`+noise+`,"children":[
	    {"id":"e","type":"ellipse","x":0,"y":0,"width":300,"height":250,"fill":"#F4A53C"},
	    {"id":"e2","type":"ellipse","x":200,"y":150,"width":300,"height":250,"fill":"#3B82F6"}]},
	  {"id":"sheet","type":"rectangle","x":150,"y":120,"width":300,"height":200,"rotation":8,"cornerRadius":20,`+noise+`}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &stubDocument{}, cv: newCanvas(doc)}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	a.cv.zoom, a.cv.panX, a.cv.panY, a.cv.scene = 3.7, -900.3, -400.6, sceneCache{}
	tt.Advance(16 * time.Millisecond)
	settle(tt)
	tt.Advance(16 * time.Millisecond)
	tt.Wheel(pt(700, 450), 91, 37, false, 0)
	matchesFullPaint(t, a, tt, "a zoomed pan")
}
