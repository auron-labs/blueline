package editor

import (
	"blueline/internal/ble"
	"blueline/internal/testsupport/benchdoc"
	"path/filepath"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// catTail is a group of the grumpy cat drawing that nothing else covers.
const catTail = "frame-940895787/group-537581061"

// catHead is the largest part of the drawing.
const catHead = "frame-940895787/group-159157740"

// openCat opens the repository's grumpy cat, a drawing of six hundred paths
// holding close to a million curves, wired as the app wires an open art file:
// its edits are published to the designs that import it, and the canvas runs
// its after-edit work. The whole drawing is in view.
func openCat(tb testing.TB, scale float32) (*editorApp, *ui.Tester) {
	tb.Helper()
	path, err := filepath.Abs("../../.blueline/grumpy-cat.art.ble")
	if err != nil {
		tb.Fatal(err)
	}
	a := newBenchEditorOn(tb, func(string) (benchdoc.Paths, error) { return benchdoc.Paths{Design: path}, nil })
	host := newTestHost(nil)
	host.RegisterSession("", path, a.cv.Session)
	a.cv.AfterEdit = canvasAfterEdit(a.cv, func() {})
	tt := newTester(a.view, 1440, 900)
	if scale != 1 {
		tt.SetScale(scale)
	}
	tt.Frame()
	a.cv.zoomFitAll()
	// The mask of a path is kept from its third frame.
	for range 4 {
		settle(tt)
	}
	rest(tb, a, tt)
	return a, tt
}

// frameTimes times the frames of a benchmark. The time of an operation is
// the mean of them; the slowest is how long the window stalls, which is what
// a drawing that is heavy to paint is felt by.
type frameTimes struct {
	b       *testing.B
	slowest time.Duration
	frames  int
}

// frame times step, which ends with one frame.
func (f *frameTimes) frame(step func()) {
	start := time.Now()
	step()
	f.slowest = max(f.slowest, time.Since(start))
	f.frames++
}

// report adds the slowest frame to the benchmark's results, and how many
// frames each operation took when it took more than one.
func (f *frameTimes) report() {
	f.b.ReportMetric(float64(f.slowest.Microseconds())/1000, "ms/slowest-frame")
	if f.b.N > 0 && f.frames > f.b.N {
		f.b.ReportMetric(float64(f.frames)/float64(f.b.N), "frames/op")
	}
}

// BenchmarkCatFile works in a complex art file at the two display scales:
// moving the pointer over the drawing, panning, zooming, and dragging one
// part of it a pointer step per frame. Beside the time of a step it reports
// the slowest frame.
func BenchmarkCatFile(b *testing.B) {
	for _, display := range []struct {
		name  string
		scale float32
	}{{"1x", 1}, {"2x", 2}} {
		b.Run(display.name+"/hover", func(b *testing.B) {
			a, tt := openCat(b, display.scale)
			at := partPoint(b, a, tt, catTail)
			frames := frameTimes{b: b}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; b.Loop(); i++ {
				frames.frame(func() { tt.MoveTo(pt(at.X+float32(i%200), at.Y-float32(i%150))) })
			}
			frames.report()
		})
		b.Run(display.name+"/pan", func(b *testing.B) {
			a, tt := openCat(b, display.scale)
			at := partPoint(b, a, tt, catTail)
			frames := frameTimes{b: b}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; b.Loop(); i++ {
				frames.frame(func() { tt.Wheel(at, 0, float32(20-40*(i/10%2)), false, 0) })
			}
			frames.report()
		})
		b.Run(display.name+"/zoom", func(b *testing.B) {
			a, tt := openCat(b, display.scale)
			at := partPoint(b, a, tt, catTail)
			frames := frameTimes{b: b}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; b.Loop(); i++ {
				scale := float32(1.05)
				if i%2 == 1 {
					scale = 1 / scale
				}
				frames.frame(func() { tt.Pinch(at, scale) })
			}
			frames.report()
		})
		// A zoom that rests: the frames from a step of the zoom until the
		// drawing shows exactly at its new size.
		b.Run(display.name+"/zoom-rest", func(b *testing.B) {
			a, tt := openCat(b, display.scale)
			at := partPoint(b, a, tt, catTail)
			frames := frameTimes{b: b}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; b.Loop(); i++ {
				scale := float32(1.05)
				if i%2 == 1 {
					scale = 1 / scale
				}
				frames.frame(func() { tt.Pinch(at, scale) })
				for n := 0; !a.cv.scene.exact; n++ {
					if n > 1000 {
						b.Fatal("the drawing was not painted at its new size")
					}
					frames.frame(tt.Frame)
				}
			}
			frames.report()
		})
		b.Run(display.name+"/drag", func(b *testing.B) {
			a, tt := openCat(b, display.scale)
			a.cv.Sel = []string{catTail}
			settle(tt)
			at := partPoint(b, a, tt, catTail)
			tt.Press(at, 0)
			// The press takes the part of the drawing under the pointer.
			if len(a.cv.Sel) != 1 || a.cv.Sel[0] == "frame-940895787" {
				b.Fatalf("the press selected %v, want one part of the drawing", a.cv.Sel)
			}
			part := a.cv.FindPath(a.cv.Sel[0]).Source
			x := part.NumOr("x", 0)
			frames := frameTimes{b: b}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; b.Loop(); i++ {
				frames.frame(func() { tt.MoveTo(pt(at.X+float32(5+i%40), at.Y+float32(5+i%40))) })
			}
			b.StopTimer()
			frames.report()
			if part.NumOr("x", 0) == x {
				b.Fatalf("%s was not dragged", a.cv.Sel[0])
			}
			tt.Release(at)
		})
	}
	// Close in, where the drawing fills the canvas: a pan paints the strip of
	// it that comes into view.
	b.Run("1x/pan-close", func(b *testing.B) {
		a, tt := openCat(b, 1)
		head := a.cv.layout().Boxes.At(a.cv.FindPath(catHead))
		a.cv.zoomAt(a.cv.toScreen(ble.Point{X: head.X + head.W/2, Y: head.Y + head.H/2}), 3)
		for range 4 {
			settle(tt)
		}
		rest(b, a, tt)
		at := partPoint(b, a, tt, catHead)
		frames := frameTimes{b: b}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; b.Loop(); i++ {
			frames.frame(func() { tt.Wheel(at, 0, float32(20-40*(i/10%2)), false, 0) })
		}
		frames.report()
	})
	// An edit made while the artboard is selected, which the inspector previews.
	b.Run("1x/edit-previewed", func(b *testing.B) {
		a, tt := openCat(b, 1)
		a.cv.Sel = []string{"frame-940895787"}
		settle(tt)
		tail := a.cv.Doc.Find("group-537581061")
		frames := frameTimes{b: b}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; b.Loop(); i++ {
			frames.frame(func() {
				if err := a.cv.WS.EditSimple("Move", func(*ble.Document) { tail.Set("x", float64(455+i%2*10)) }); err != nil {
					b.Fatal(err)
				}
				update(nil, func() {})
				tt.Frame()
			})
		}
		frames.report()
	})
}
