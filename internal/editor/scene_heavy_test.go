package editor

import (
	"blueline/internal/ble"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// fur is the path data of rows by rows tufts about size across, cell apart:
// a path of thousands of curves, as tracing a texture gives.
func fur(rows int, size, cell float64) string {
	var b strings.Builder
	for i := range rows * rows {
		cx, cy := float64(i%rows)*cell+cell/2, float64(i/rows)*cell+cell/2
		r := size / 2
		fmt.Fprintf(&b, "M%.2f %.2f", cx+r, cy)
		for k := 1; k <= 8; k++ {
			a, mid := float64(k)*math.Pi/4, (float64(k)-0.5)*math.Pi/4
			out := r * (1.1 + 0.25*math.Sin(float64(i+3*k)))
			fmt.Fprintf(&b, "Q%.2f %.2f %.2f %.2f", cx+out*math.Cos(mid), cy+out*math.Sin(mid), cx+r*math.Cos(a), cy+r*math.Sin(a))
		}
		b.WriteByte('Z')
	}
	return b.String()
}

// openHeavyArt opens an art file whose drawing is heavy to paint: parts that
// overlap, each of layers of fur over a ground, one of them held to a mask.
func openHeavyArt(t *testing.T) (*editorApp, *ui.Tester) {
	t.Helper()
	var parts strings.Builder
	for i, c := range []struct {
		x, y         int
		ground, tuft string
	}{{20, 20, "#2B2320", "#6B5A52"}, {180, 60, "#7A3B2E", "#E8A090"}, {90, 170, "#1F3A5F", "#8FB8E8"}, {300, 150, "#2E5A3B", "#A0E8B0"}} {
		mask := ""
		if i == 2 {
			mask = `{"id":"hole2","type":"ellipse","mask":true,"x":10,"y":10,"width":220,"height":180},`
		}
		fmt.Fprintf(&parts, `{"id":"part%d","type":"group","x":%d,"y":%d,"width":240,"height":200,"children":[%s
  {"id":"ground%d","type":"path","x":0,"y":0,"width":240,"height":200,"viewBox":[0,0,240,200],"fill":"%s","geometry":"M10 20Q120 -10 230 20Q250 100 230 180Q120 210 10 180Q-10 100 10 20Z"},
  {"id":"fur%d","type":"path","x":0,"y":0,"width":240,"height":200,"viewBox":[0,0,240,200],"fillRule":"evenodd","fill":"%s","opacity":0.7,"geometry":"%s"},
  {"id":"shine%d","type":"path","x":0,"y":0,"width":240,"height":200,"viewBox":[0,0,240,200],"fill":"#FFFFFF","opacity":0.25,"geometry":"%s"}]},`,
			i, c.x, c.y, mask, i, c.ground, i, c.tuft, fur(40, 4.5, 5.5), i, fur(36, 3, 6))
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","blueline":{"schemaVersion":1,"art":{}},"children":[
 {"id":"board","type":"frame","layout":"none","clip":true,"x":0,"y":0,"width":560,"height":380,"fill":"#F4EFE6","children":[`+
		strings.TrimSuffix(parts.String(), ",")+`]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &stubDocument{}, cv: newCanvas(doc)}
	tt := newTester(a.view, 1440, 900)
	for range 3 {
		settle(tt)
	}
	if a.cv.scene.work < heavyWork || !a.cv.scene.rough {
		t.Fatalf("the drawing holds %d to paint, under the %d that make a scene heavy", a.cv.scene.work, heavyWork)
	}
	return a, tt
}

// canvasPixels is what the window shows of the canvas.
func canvasPixels(t *testing.T, tt *ui.Tester) []byte {
	t.Helper()
	view, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	return pixelsIn(tt, view)
}

// offFullPaint is how far the canvas is from what painting the whole scene
// afresh shows: the greatest difference of a channel, and the mean.
func offFullPaint(t *testing.T, a *editorApp, tt *ui.Tester) (worst int, mean float64) {
	t.Helper()
	got := slices.Clone(canvasPixels(t, tt))
	a.cv.scene = sceneCache{}
	settle(tt)
	want := canvasPixels(t, tt)
	if len(got) != len(want) {
		t.Fatal("the canvas changed size")
	}
	sum := 0
	for i := range got {
		d := int(got[i]) - int(want[i])
		if d < 0 {
			d = -d
		}
		sum += d
		worst = max(worst, d)
	}
	return worst, float64(sum) / float64(len(got))
}

// rest runs frames until the canvas shows the scene as asked for and nothing
// more of it is being painted, and returns how many of them painted part of
// the whole scene. It reads the window after each frame, as a display shows
// each: the tester paints a bitmap only when the window is read, and a scene
// painted over several frames builds each frame's bitmap on the one before.
func rest(t testing.TB, a *editorApp, tt *ui.Tester) (painting int) {
	t.Helper()
	c := &a.cv.scene
	for range 600 {
		// A very heavy scene has a margin, painted after the scene itself.
		margin := c.heavy() && c.work >= marginWork
		if c.exact && c.slow == nil && c.refill == nil && c.building == nil && margin == (c.margin > 0) && (c.sized || !margin) {
			return painting
		}
		if c.slow != nil {
			painting++
		}
		tt.Frame()
		tt.Image()
	}
	t.Fatal("the scene was not painted as asked for")
	return 0
}

// lookAt fills the canvas with the layer at path, and lets the scene be
// painted at that size.
func lookAt(t *testing.T, a *editorApp, tt *ui.Tester, path string) {
	t.Helper()
	a.cv.Sel = []string{path}
	a.cv.zoomFitSel()
	settle(tt)
	tt.Image()
	rest(t, a, tt)
	settle(tt)
}

// docPoint is the window point over the document point (x, y).
func docPoint(t *testing.T, a *editorApp, tt *ui.Tester, x, y float64) ui.Point {
	t.Helper()
	view, _ := tt.Find("Design canvas")
	at := a.cv.toScreen(ble.Point{X: x, Y: y})
	return pt(view.X+float32(at.X), view.Y+float32(at.Y))
}

// partPoint is the window point over the middle of the layer at path.
func partPoint(t testing.TB, a *editorApp, tt *ui.Tester, path string) ui.Point {
	t.Helper()
	view, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	e := a.cv.FindPath(path)
	if e == nil {
		t.Fatalf("no layer %s", path)
	}
	r := a.cv.scrRect(a.cv.layout().Boxes.At(e))
	return pt(view.X+r.X+r.W/2, view.Y+r.Y+r.H/2)
}

// A heavy scene is not painted for every step of a zoom: it shows what it
// has, scaled, until the zoom rests. Then it is painted over several frames,
// none of which waits for all of it, and shows what it had until it is whole.
func TestHeavySceneShowsAZoomScaledUntilItRests(t *testing.T) {
	a, tt := openHeavyArt(t)
	at := partPoint(t, a, tt, "board/part1")
	tt.Image()
	tt.Advance(16 * time.Millisecond)
	tt.Pinch(at, 1.15)
	tt.Advance(16 * time.Millisecond)
	tt.Pinch(at, 1.1)
	if a.cv.scene.zoom == a.cv.zoom || a.cv.scene.slow != nil {
		t.Fatal("the scene was painted for a step of the zoom")
	}
	painted := a.cv.scene.zoom
	scaled := slices.Clone(canvasPixels(t, tt))
	// While the zoom has not rested, and while the scene is being painted,
	// the canvas shows the same scaled picture.
	for a.cv.scene.slow == nil {
		tt.Frame()
		tt.Image()
		if a.cv.scene.exact {
			t.Fatal("the scene was painted in one frame")
		}
	}
	if a.cv.scene.work <= heavyWork {
		t.Fatalf("the scene holds %d to paint, which one stretch paints", a.cv.scene.work)
	}
	if !slices.Equal(scaled, canvasPixels(t, tt)) {
		t.Error("part of the scene showed before all of it was painted")
	}
	// One frame has painted a stretch of it: the rest takes one more or more.
	if frames := rest(t, a, tt); frames < 1 {
		t.Error("the scene was painted in one frame")
	}
	if a.cv.scene.zoom != a.cv.zoom {
		t.Fatal("the scene is not painted at the zoom asked for")
	}
	exact := slices.Clone(canvasPixels(t, tt))
	off := func(a, b []byte) float64 {
		sum := 0
		for i := range a {
			sum += max(int(a[i])-int(b[i]), int(b[i])-int(a[i]))
		}
		return float64(sum) / float64(len(a))
	}
	// Scaled, it was nearly the drawing at its new size.
	if d := off(scaled, exact); d > 6 || d == 0 {
		t.Errorf("scaled, the scene differs from the exact one by %.2f a channel", d)
	}
	if worst, _ := offFullPaint(t, a, tt); worst != 0 {
		t.Errorf("rested, the scene differs from a fresh paint by %d", worst)
	}
	// Past a doubling, what it has shows too little: it is painted without
	// waiting for the zoom to rest, and goes on being painted at that zoom
	// while the zoom goes on.
	tt.Advance(16 * time.Millisecond)
	tt.Pinch(at, 2.2)
	tt.Image()
	began := a.cv.scene.slow
	if began == nil || a.cv.scene.exact {
		t.Fatal("zoomed past a doubling, the scene waits for the zoom to rest")
	}
	tt.Pinch(at, 1.05)
	tt.Image()
	if a.cv.scene.slow != began && a.cv.scene.zoom == painted {
		t.Error("the zoom went on, and the paint begun for it was left")
	}
	rest(t, a, tt)
	if a.cv.scene.zoom != a.cv.zoom {
		t.Fatal("the scene is not painted at the zoom asked for")
	}
	if worst, _ := offFullPaint(t, a, tt); worst != 0 {
		t.Errorf("rested after a far zoom, the scene differs from a fresh paint by %d", worst)
	}
}

// A pan, an edit or a resize while a heavy scene is being painted over frames
// is caught up with: the canvas ends showing what a fresh paint shows.
func TestHeavySceneBeingPaintedFollowsAPanAndAnEdit(t *testing.T) {
	for name, then := range map[string]func(a *editorApp, tt *ui.Tester, at ui.Point){
		"a pan": func(_ *editorApp, tt *ui.Tester, at ui.Point) { tt.Wheel(at, 14, 9, false, 0) },
		"an edit": func(a *editorApp, tt *ui.Tester, _ ui.Point) {
			if err := a.cv.WS.EditSimple("Edit", func(d *ble.Document) { d.Find("ground0").Set("fill", "#000000") }); err != nil {
				t.Fatal(err)
			}
			update(nil, func() {})
			tt.Frame()
		},
		"a resize": func(_ *editorApp, tt *ui.Tester, _ ui.Point) {
			tt.Resize(1300, 820)
			tt.Image()
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, tt := openHeavyArt(t)
			at := partPoint(t, a, tt, "board/part1")
			tt.Image()
			tt.Advance(16 * time.Millisecond)
			tt.Pinch(at, 1.2)
			for a.cv.scene.slow == nil {
				tt.Frame()
				tt.Image()
			}
			then(a, tt, at)
			tt.Image()
			rest(t, a, tt)
			if worst, mean := offFullPaint(t, a, tt); worst > 4 {
				t.Errorf("the canvas differs from a fresh paint by %d at most, %.4f a channel", worst, mean)
			}
		})
	}
}

// While a part of a heavy drawing is dragged, the rest is kept as what lies
// below it and what lies above, and the part moves as a picture of itself.
// When it rests the canvas shows what a fresh paint does.
func TestLayerDraggedInAHeavySceneIsPaintedFromShares(t *testing.T) {
	a, tt := openHeavyArt(t)
	lookAt(t, a, tt, "board/part1")
	// Where no other part is over this one.
	at := docPoint(t, a, tt, 280, 100)
	tt.Advance(16 * time.Millisecond)
	tt.Press(at, 0)
	if len(a.cv.Sel) != 1 || !strings.HasPrefix(a.cv.Sel[0], "board/part1") {
		t.Fatalf("the press selected %v", a.cv.Sel)
	}
	part := a.cv.Sel[0]
	before := a.cv.layout().Boxes.At(a.cv.FindPath(part))
	// The shares are painted over the first frames of the drag, in which
	// the bitmap goes on showing the part where it was.
	building := 0
	for i := 0; a.cv.scene.held == nil; i++ {
		if i > 200 {
			t.Fatal("the scene was not put in shares about the part")
		}
		tt.MoveTo(pt(at.X+float32(9+i%2), at.Y+5))
		tt.Image()
		if a.cv.scene.held == nil {
			building++
			if a.cv.scene.building == nil || a.cv.scene.exact {
				t.Fatal("the drag's first steps neither painted the part moved nor began the shares")
			}
			if a.cv.scene.gen == a.cv.LayoutGen() {
				t.Fatal("the scene was painted before its shares were")
			}
		}
	}
	if building < 1 {
		t.Error("the shares were painted in the frame that first moved the part")
	}
	for i := range 6 {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(pt(at.X+float32(16+7*i), at.Y+float32(9+4*i)))
		held := a.cv.scene.held
		if held == nil || held.lift == nil || held.layer != a.cv.FindPath(part) {
			t.Fatalf("step %d of the drag: the scene is not kept in shares about the part (held %v, building %v, slow %v, exact %v)", i, held != nil, a.cv.scene.building != nil, a.cv.scene.slow != nil, a.cv.scene.exact)
		}
		// The part moves as the picture made of it when the shares were done.
		if !held.rough {
			t.Fatalf("step %d of the drag: the part was painted, not shown from its picture", i)
		}
	}
	if after := a.cv.layout().Boxes.At(a.cv.FindPath(part)); after == before {
		t.Fatal("the part did not move")
	}
	// A step that leaves the part where it is changes nothing: the pointer
	// held still, or a snap holding the part.
	held, relaid, gen := a.cv.scene.held, a.cv.RelaidGen(), a.cv.LayoutGen()
	for range 3 {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(pt(at.X+float32(16+7*5), at.Y+float32(9+4*5)))
	}
	if a.cv.RelaidGen() != relaid || a.cv.LayoutGen() != gen || a.cv.scene.held != held || a.cv.scene.slow != nil {
		t.Fatalf("a step that moved nothing laid the design out again (%d to %d, in full %d to %d) or painted it", gen, a.cv.LayoutGen(), relaid, a.cv.RelaidGen())
	}
	// Moved as a picture, the part is within a pixel of where it belongs.
	if _, mean := offFullPaint(t, a, tt); mean > 6 {
		t.Errorf("mid-drag the canvas differs from a fresh paint by %.2f a channel", mean)
	}
	// The scene was painted afresh for that: the next steps make the shares anew.
	for i := 0; a.cv.scene.held == nil || !a.cv.scene.held.rough; i++ {
		if i > 200 {
			t.Fatal("the drag went on, and the part is not shown from its picture")
		}
		tt.MoveTo(pt(at.X+float32(60+i%3), at.Y+40))
		tt.Image()
	}
	tt.MoveTo(pt(at.X+64, at.Y+43))
	tt.Advance(2 * settleAfter)
	if a.cv.scene.held == nil || a.cv.scene.held.rough {
		t.Fatal("the drag rested, and the part was not painted exactly")
	}
	tt.Release(pt(at.X+64, at.Y+43))
	if worst, mean := offFullPaint(t, a, tt); worst > 2 {
		t.Errorf("rested, the canvas differs from a fresh paint by %d at most, %.4f a channel", worst, mean)
	}
}

// A change to one layer of a heavy scene other than a move paints that layer
// between the shares kept of the rest, and a small one only where it is.
func TestEditsInAHeavySceneMatchAFullPaint(t *testing.T) {
	a, tt := openHeavyArt(t)
	edit := func(id, key string, v any) {
		t.Helper()
		if err := a.cv.WS.EditSimple("Edit", func(d *ble.Document) { d.Find(id).Set(key, v) }); err != nil {
			t.Fatal(err)
		}
		update(nil, func() {})
		tt.Frame()
		tt.Image()
	}
	check := func(step string) {
		t.Helper()
		// A change to most of the scene is painted over the frames after it.
		tt.Image()
		rest(t, a, tt)
		if worst, mean := offFullPaint(t, a, tt); worst > 4 {
			t.Errorf("after %s, the canvas differs from a fresh paint by %d at most, %.4f a channel", step, worst, mean)
		}
	}
	// A small change is painted where it is.
	edit("ground0", "fill", "#000000")
	if a.cv.scene.held != nil {
		t.Fatal("shares were kept for a change to a small part of the view")
	}
	check("a fill")
	// A whole part that fills the view, under and over others.
	lookAt(t, a, tt, "board/part2")
	edit("part2", "opacity", 0.5)
	tt.Image()
	rest(t, a, tt)
	if a.cv.scene.held == nil || a.cv.scene.held.lift != nil {
		t.Fatal("a part that changed is not painted between shares of the rest")
	}
	check("a part's opacity")
	edit("part2", "opacity", 0.9)
	edit("part2", "width", 200.)
	check("a part's size")
	// A layer a mask holds.
	edit("fur2", "fill", "#FFD400")
	check("the fill of a layer under a mask")
	// A change of the tree is painted where it is, without shares.
	if err := a.cv.WS.EditSimple("Remove", func(d *ble.Document) { d.Find("shine1").Remove() }); err != nil {
		t.Fatal(err)
	}
	update(nil, func() {})
	tt.Frame()
	tt.Image()
	if a.cv.scene.held != nil {
		t.Error("shares were kept over a change of the tree")
	}
	check("a layer removed")
	a.cv.WS.Undo()
	update(nil, func() {})
	tt.Frame()
	tt.Image()
	check("an undo")
}

// The previews of a heavy artboard are painted once its edits rest, from one
// picture of it.
func TestHeavyArtboardPreviewWaitsForEditsToRest(t *testing.T) {
	a, tt := openHeavyArt(t)
	a.cv.Sel = []string{"board"}
	update(nil, func() {})
	for range 2 {
		settle(tt)
	}
	shown := func() [][]byte {
		labels := []string{"64 pixels on light", "32 pixels on light", "16 pixels on light", "64 pixels on dark"}
		out := make([][]byte, 0, len(labels))
		for _, label := range labels {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("the artboard has no preview of %s", label)
			}
			out = append(out, slices.Clone(pixelsIn(tt, r)))
		}
		return out
	}
	before := shown()
	blank := image.NewRGBA(image.Rect(0, 0, 64, 64)).Pix
	if slices.Equal(before[0], blank) || slices.Equal(before[2][:16], blank[:16]) && slices.Equal(before[2], blank[:len(before[2])]) {
		t.Fatal("the previews are empty")
	}
	tt.Advance(16 * time.Millisecond)
	if err := a.cv.WS.EditSimple("Edit", func(d *ble.Document) { d.Find("board").Set("fill", "#0000FF") }); err != nil {
		t.Fatal(err)
	}
	update(nil, func() {})
	tt.Frame()
	if now := shown(); !slices.Equal(now[0], before[0]) {
		t.Error("the preview of a heavy drawing was painted with the edit")
	}
	tt.Advance(2 * settleAfter)
	tt.Frame()
	after := shown()
	for i := range after {
		if slices.Equal(after[i], before[i]) {
			t.Errorf("preview %d did not follow the drawing once the edit rested", i)
		}
	}
}

// A very heavy scene is painted with a margin around the area showing it: a
// pan within the margin paints nothing, the margin is painted again ahead of
// the pan once half of it is used up, and a pan that outruns it is painted
// as any pan is. Whatever the pan, the canvas shows what a fresh paint does.
func TestVeryHeavySceneIsPaintedPastItsArea(t *testing.T) {
	was := marginWork
	marginWork = heavyWork
	defer func() { marginWork = was }()
	a, tt := openHeavyArt(t)
	lookAt(t, a, tt, "board/part1")
	c := &a.cv.scene
	view, _ := tt.Find("Design canvas")
	// margin runs frames until the bitmap has its margin: it is painted
	// after the scene, over the next frames.
	margin := func() {
		t.Helper()
		for i := 0; ; i++ {
			view, _ = tt.Find("Design canvas")
			if w, h := c.canvas.Size(); c.exact && c.refill == nil && c.sized && w == int(view.W)+2*sceneMargin && h == int(view.H)+2*sceneMargin {
				return
			}
			if i > 300 {
				w, h := c.canvas.Size()
				t.Fatalf("the bitmap is %d by %d for an area of %v by %v", w, h, view.W, view.H)
			}
			tt.Frame()
			tt.Image()
		}
	}
	margin()
	at := pt(view.X+view.W/2, view.Y+view.H/2)
	pan := func(dx, dy float32) {
		tt.Wheel(at, dx, dy, false, 0)
		tt.Image()
	}
	// Within the margin the bitmap stays where it is, and nothing is painted.
	ox, oy, whole := c.ox, c.oy, c.wholes
	for range 3 {
		pan(12, 9)
	}
	if c.ox != ox || c.oy != oy || c.refill != nil || !c.exact {
		t.Fatalf("a pan within the margin moved the bitmap (%d, %d to %d, %d) or painted it", ox, oy, c.ox, c.oy)
	}
	// Past half of it, the margin is painted again while the pan goes on:
	// the bitmap is then one that lies about the area again.
	for i := 0; i < 40 && (c.ox == ox || c.refill != nil); i++ {
		pan(12, 9)
		if !c.exact {
			t.Fatal("a pan within the margin showed the scene roughly")
		}
	}
	if c.ox == ox || c.wholes != whole {
		t.Fatalf("the margin was not painted again ahead of the pan (bitmap moved: %v, whole paints %d to %d)", c.ox != ox, whole, c.wholes)
	}
	if worst, mean := offFullPaint(t, a, tt); worst > 4 {
		t.Errorf("after pans within the margin, the canvas differs from a fresh paint by %d at most, %.4f a channel", worst, mean)
	}
	// A pan that outruns the margin is painted in its frame.
	margin()
	pan(-3*sceneMargin, 2*sceneMargin)
	if !c.exact {
		t.Fatal("a pan past the margin showed the scene roughly")
	}
	if worst, mean := offFullPaint(t, a, tt); worst > 4 {
		t.Errorf("after a pan past the margin, the canvas differs from a fresh paint by %d at most, %.4f a channel", worst, mean)
	}
	// An area that grows past the bitmap shows what there is, and the rest
	// once it is painted.
	margin()
	tt.Resize(1440+3*sceneMargin, 900+3*sceneMargin)
	tt.Image()
	rest(t, a, tt)
	if worst, mean := offFullPaint(t, a, tt); worst > 4 {
		t.Errorf("after the area grew, the canvas differs from a fresh paint by %d at most, %.4f a channel", worst, mean)
	}
}
