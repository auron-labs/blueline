package editor

import (
	"blueline/internal/ble"
	"image"
	"testing"
	"time"
)

// A pan or an edit paints only part of the scene again; the window must look
// exactly as it does when the whole scene is painted afresh.
func TestPartialScenePaintMatchesFullPaint(t *testing.T) {
	a := newBenchEditor(t)
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	check := func(step string) {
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
