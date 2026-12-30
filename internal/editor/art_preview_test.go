package editor

import (
	"blueline/internal/ble"
	"blueline/internal/testsupport/benchdoc"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// The previews of an artboard are painted again only when the drawing
// changes, and every change must reach them.
func TestArtboardPreviewFollowsTheDrawing(t *testing.T) {
	a := newBenchEditorOn(t, openArt(benchdoc.Artwork))
	tt := newTester(a.view, 1440, 900)
	tt.Frame()
	a.cv.Sel = []string{"board0"}
	update(nil, func() {})
	settle(tt)
	shown := func() []byte {
		r, ok := tt.Find("64 pixels on light")
		if !ok {
			t.Fatal("the artboard has no preview")
		}
		return pixelsIn(tt, r)
	}
	step := func(fn func(*ble.Document)) []byte {
		t.Helper()
		if err := a.cv.WS.EditSimple("Edit", fn); err != nil {
			t.Fatal(err)
		}
		tt.Advance(16 * time.Millisecond)
		update(nil, func() {})
		settle(tt)
		return shown()
	}
	before := shown()
	recoloured := step(func(d *ble.Document) { d.Find("board0").Set("fill", "#0000FF") })
	if slices.Equal(before, recoloured) {
		t.Error("a new fill did not reach the preview")
	}
	// The topmost shape, which nothing covers.
	redrawn := step(func(d *ble.Document) { d.Find("b0-s59").Set("geometry", "M0 0L100 0L50 100Z") })
	if slices.Equal(recoloured, redrawn) {
		t.Error("new path data did not reach the preview")
	}
	a.cv.WS.Undo()
	tt.Advance(16 * time.Millisecond)
	update(nil, func() {})
	settle(tt)
	if !slices.Equal(recoloured, shown()) {
		t.Error("an undo did not reach the preview")
	}
}

func pixelsIn(tt *ui.Tester, r ui.Rect) []byte {
	img := tt.Image()
	var out []byte
	area := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H)).Intersect(img.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		out = append(out, img.Pix[img.PixOffset(area.Min.X, y):img.PixOffset(area.Max.X, y)]...)
	}
	return out
}
