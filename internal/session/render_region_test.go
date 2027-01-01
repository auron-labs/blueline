package session

import (
	"blueline/internal/ble"
	"blueline/internal/testsupport/benchdoc"
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const cullDoc = `{"version":"1","children":[
 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":400,"height":200,"fill":"#FFFFFF","children":[
  {"id":"card","type":"rectangle","x":20,"y":20,"width":80,"height":60,"fill":"#3366FF",
   "effect":{"type":"shadow","shadowType":"outer","offset":{"x":30,"y":10},"blur":12,"color":"#000000"}},
  {"id":"tilted","type":"frame","layout":"none","x":150,"y":40,"width":100,"height":50,"rotation":30,"fill":"#FF8800","children":[
    {"id":"tilted-dot","type":"rectangle","x":60,"y":10,"width":30,"height":30,"fill":"#000000"}]},
  {"id":"label","type":"text","x":210,"y":150,"width":40,"height":16,"content":"A long caption that runs past its box","fontSize":14,"fill":"#000000"},
  {"id":"far","type":"rectangle","x":360,"y":120,"width":30,"height":30,"fill":"#AA0000"}]}]}`

func cullSession(t *testing.T) *Session {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(cullDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(doc)
}

func TestRegionRenderMatchesTheSameRegionOfTheWholeRender(t *testing.T) {
	s := cullSession(t)
	whole := s.renderRegion(ble.Rect{W: 400, H: 200}, 1)
	for _, region := range []ble.Rect{
		{X: 0, Y: 0, W: 200, H: 200},
		{X: 100, Y: 0, W: 120, H: 100},
		{X: 200, Y: 100, W: 200, H: 100},
		{X: 265, Y: 45, W: 70, H: 70},
		{X: 330, Y: 0, W: 70, H: 200},
	} {
		got := s.renderRegion(region, 1)
		want := whole.SubImage(image.Rect(int(region.X), int(region.Y), int(region.X+region.W), int(region.Y+region.H))).(*image.RGBA)
		for y := range int(region.H) {
			for x := range int(region.W) {
				if g, w := got.RGBAAt(x, y), want.RGBAAt(want.Rect.Min.X+x, want.Rect.Min.Y+y); g != w {
					t.Fatalf("region %v differs at (%d,%d): %v, want %v", region, x, y, g, w)
				}
			}
		}
	}
}

func TestGroupsWithoutASizePaintWhatTheyHold(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":100,"height":100,"children":[
	  {"id":"outer","type":"group","x":10,"y":10,"children":[
	   {"id":"inner","type":"group","x":10,"y":10,"rotation":90,"children":[
	    {"id":"dot","type":"rectangle","x":20,"y":-60,"width":40,"height":40,"fill":"#FF0000"}]}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Turned a quarter clockwise about (20, 20), the dot covers 40 to 80 both ways.
	img := New(doc).renderRegion(ble.Rect{W: 100, H: 100}, 1)
	if got, want := img.RGBAAt(60, 60), (color.RGBA{R: 255, A: 255}); got != want {
		t.Errorf("the middle of the dot is %v, want %v", got, want)
	}
}

// benchViewport is a typical window canvas, painted at 1x.
const (
	benchViewportW = 1440
	benchViewportH = 900
)

// forEachBenchKind runs fn as one sub-benchmark per generated document kind,
// with a function that opens a fresh session on it.
func forEachBenchKind(b *testing.B, fn func(b *testing.B, open func() *Session)) {
	kinds := []struct {
		name     string
		generate func(dir string) (benchdoc.Paths, error)
	}{
		{"multi-screen", benchdoc.MultiScreen},
		{"image-heavy", benchdoc.ImageHeavy},
		{"artwork", benchdoc.Artwork},
		{"shaded-artwork", benchdoc.ShadedArtwork},
	}
	for _, k := range kinds {
		b.Run(k.name, func(b *testing.B) {
			paths, err := k.generate(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			data, err := os.ReadFile(paths.Design)
			if err != nil {
				b.Fatal(err)
			}
			open := func() *Session {
				doc, err := ble.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
				if err != nil {
					b.Fatal(err)
				}
				return New(doc)
			}
			b.ReportAllocs()
			b.ResetTimer()
			fn(b, open)
		})
	}
}

// BenchmarkRender paints the whole document at 1x through the export path,
// with images already decoded, and reports the heap the opened and fully
// painted session keeps alive (document, layout and decoded images).
func BenchmarkRender(b *testing.B) {
	forEachBenchKind(b, func(b *testing.B, open func() *Session) {
		s := open()
		box := s.documentBox()
		s.renderRegion(box, 1) // decode images once
		b.ResetTimer()
		for b.Loop() {
			s.renderRegion(box, 1)
		}
		b.StopTimer()
		b.ReportMetric(box.W*box.H/1e6, "megapixels")
		b.ReportMetric(benchdoc.RetainedHeapMB(func() any {
			s := open()
			s.renderRegion(s.documentBox(), 1)
			return s
		}), "heap-MB")
		runtime.KeepAlive(s) // keep the baseline session out of the measured delta
	})
}

// BenchmarkFirstRender paints the whole document at 1x for the first time,
// decoding its images.
func BenchmarkFirstRender(b *testing.B) {
	forEachBenchKind(b, func(b *testing.B, open func() *Session) {
		for b.Loop() {
			b.StopTimer()
			s := open()
			box := s.documentBox()
			b.StartTimer()
			s.renderRegion(box, 1)
		}
	})
}

// BenchmarkRenderViewport paints one window-sized region at 1x, the cost of
// a canvas frame at that size.
func BenchmarkRenderViewport(b *testing.B) {
	forEachBenchKind(b, func(b *testing.B, open func() *Session) {
		s := open()
		box := ble.Rect{X: 0, Y: 0, W: benchViewportW, H: benchViewportH}
		s.renderRegion(box, 1)
		b.ResetTimer()
		for b.Loop() {
			s.renderRegion(box, 1)
		}
	})
}

// Pages rendered one after another in one window must each match the page
// rendered in a window of its own, including pages of the same size, which
// the window might take for an unchanged frame.
func TestOffscreenReuseRendersEachPage(t *testing.T) {
	const doc = `{"version":"1","children":[
 {"id":"a","type":"frame","layout":"none","x":0,"y":0,"width":120,"height":80,"fill":"#FFFFFF","children":[
  {"id":"a-dot","type":"rectangle","x":10,"y":10,"width":30,"height":30,"fill":"#3366FF"},
  {"id":"a-text","type":"text","x":10,"y":50,"content":"First","fontSize":14,"fill":"#000000"}]},
 {"id":"b","type":"frame","layout":"none","x":200,"y":0,"width":120,"height":80,"fill":"#FFEEDD","children":[
  {"id":"b-dot","type":"ellipse","x":70,"y":30,"width":40,"height":40,"fill":"#AA0000"},
  {"id":"b-text","type":"text","x":10,"y":10,"content":"Second page","fontSize":12,"fill":"#222222"}]},
 {"id":"c","type":"frame","layout":"none","x":400,"y":0,"width":60,"height":200,"fill":"#00AA00"}]}`
	d, err := ble.Parse(strings.NewReader(doc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(d)
	var o offscreen
	for round := range 2 {
		for _, e := range s.Layout().Roots {
			b := s.Layout().Boxes.At(e)
			s.paintNode(&o, e, b, 2)
			var own offscreen
			s.paintNode(&own, e, b, 2)
			got, want := o.image(), own.image()
			if got.Bounds() != want.Bounds() {
				t.Fatalf("round %d, %s: bounds %v, want %v", round, e.Node.ID, got.Bounds(), want.Bounds())
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("round %d, %s: the reused window drew a different picture", round, e.Node.ID)
			}
		}
	}
}

// A handler's signal writes wait for it to return, which must not leave a
// reused window at the size of its last picture.
func TestRenderOffscreenInsideAHandlerDrawsAtItsOwnSize(t *testing.T) {
	var sizes []ui.Rect
	render := func(w, h float64) {
		RenderOffscreen(w, h, style.Transparent, func(_ *ui.Painter, r ui.Rect) { sizes = append(sizes, r) })
	}
	render(80, 60) // leaves a window to reuse
	sizes = nil
	tt := ui.NewTester(func() {
		ui.Text("Preview").OnClick(func() {
			render(300, 120)
			render(40, 250)
		})
	}, 100, 100)
	if err := tt.Click("Preview"); err != nil {
		t.Fatal(err)
	}
	if want := []ui.Rect{{W: 300, H: 120}, {W: 40, H: 250}}; !slices.Equal(sizes, want) {
		t.Fatalf("drew in %v, want %v", sizes, want)
	}
}

// A render keeps what it measured for the next one, which must still show an
// edit made in between, a moved region, and nothing of a layer hidden since.
func TestRenderAfterEditMatchesFreshSession(t *testing.T) {
	s := cullSession(t)
	region := ble.Rect{X: 100, Y: 0, W: 200, H: 200}
	s.renderRegion(ble.Rect{W: 400, H: 200}, 1)
	for _, edit := range []struct {
		id, property string
		value        any
	}{
		{"far", "x", 180.0},
		{"card", "effect", ble.NewEffect(ble.EffectDropShadow)},
		{"tilted", "enabled", false},
	} {
		if err := s.WS.EditSimple("Edit", func(d *ble.Document) { d.Find(edit.id).Set(edit.property, edit.value) }); err != nil {
			t.Fatal(err)
		}
		text, err := s.Doc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := ble.Parse(bytes.NewReader(text), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if got, want := s.renderRegion(region, 2), New(fresh).renderRegion(region, 2); !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("after changing %s of %s the render differs from a fresh session's", edit.property, edit.id)
		}
	}
}

func TestEvenOddPathLeavesItsHoleOpen(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"ring","type":"path","x":0,"y":0,"width":80,"height":80,"fillRule":"evenodd","geometry":"M0 0H80V80H0Z M20 20H60V60H20Z",
  "fill":{"type":"gradient","gradientType":"radial","colors":[{"color":"#FF0000","position":0},{"color":"#0000FF","position":1}]}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	img := New(doc).renderRegion(ble.Rect{W: 80, H: 80}, 1)
	if hole := img.RGBAAt(40, 40); hole.A != 0 {
		t.Errorf("the hole is filled with %v", hole)
	}
	if near, far := img.RGBAAt(40, 15), img.RGBAAt(2, 2); near.R <= far.R || far.B <= near.B {
		t.Errorf("the radial gradient is flat: %v near the centre, %v at the corner", near, far)
	}
}
