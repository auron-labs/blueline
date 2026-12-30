package editor

import (
	"blueline/internal/ble"
	"blueline/internal/testsupport/benchdoc"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// BenchmarkArtworkFrame paints frames of a design full of placed vector
// artwork, plain and with shadows and grain: zooming, which paints all that
// shows; panning, which paints the strip it uncovers; and an edit that moves
// one drawing.
func BenchmarkArtworkFrame(b *testing.B) {
	for _, kind := range []struct {
		name     string
		generate func(dir string) (benchdoc.Paths, error)
	}{{"plain", benchdoc.Artwork}, {"shaded", benchdoc.ShadedArtwork}} {
		for _, step := range []struct {
			name string
			run  func(a *editorApp, tt *ui.Tester, i int)
		}{
			{"zoom", func(_ *editorApp, tt *ui.Tester, i int) {
				scale := float32(1.05)
				if i%2 == 1 {
					scale = 1 / scale
				}
				tt.Pinch(pt(800, 400), scale)
			}},
			{"pan", func(_ *editorApp, tt *ui.Tester, i int) {
				tt.Wheel(pt(800, 400), 0, float32(20-40*(i/10%2)), false, 0)
			}},
			{"edit", func(a *editorApp, tt *ui.Tester, i int) {
				placed := a.cv.Doc.Find("p8")
				if err := a.cv.WS.EditSimple("Move", func(*ble.Document) { placed.Set("x", 720+float64(i%2*10)) }); err != nil {
					b.Fatal(err)
				}
				update(nil, func() {})
				tt.Frame()
			}},
		} {
			b.Run(kind.name+"/"+step.name, func(b *testing.B) {
				a := newBenchEditorOn(b, kind.generate)
				tt := newTester(a.view, 1440, 900)
				settle(tt)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; b.Loop(); i++ {
					tt.Advance(16 * time.Millisecond)
					step.run(a, tt, i)
				}
			})
		}
	}
}

// openArt is generate with its art file as the design to open.
func openArt(generate func(dir string) (benchdoc.Paths, error)) func(dir string) (benchdoc.Paths, error) {
	return func(dir string) (benchdoc.Paths, error) {
		p, err := generate(dir)
		return benchdoc.Paths{Design: p.Library}, err
	}
}

// BenchmarkArtFile works in an open art file with an artboard selected, which
// the inspector previews small: moving one shape of the drawing, and moving
// the pointer over it.
func BenchmarkArtFile(b *testing.B) {
	open := func(b *testing.B) (*editorApp, *ui.Tester) {
		b.Helper()
		a := newBenchEditorOn(b, openArt(benchdoc.ShadedArtwork))
		tt := newTester(a.view, 1440, 900)
		tt.Frame()
		a.cv.Sel = []string{"board0"}
		update(nil, func() {})
		settle(tt)
		if _, ok := tt.Find("16 pixels on light"); !ok {
			b.Fatal("the artboard has no preview")
		}
		b.ReportAllocs()
		b.ResetTimer()
		return a, tt
	}
	b.Run("edit", func(b *testing.B) {
		a, tt := open(b)
		shape := a.cv.Doc.Find("b0-s1")
		for i := 0; b.Loop(); i++ {
			tt.Advance(16 * time.Millisecond)
			if err := a.cv.WS.EditSimple("Move", func(*ble.Document) { shape.Set("x", float64(71+i%2*10)) }); err != nil {
				b.Fatal(err)
			}
			update(nil, func() {})
			tt.Frame()
		}
	})
	b.Run("hover", func(b *testing.B) {
		_, tt := open(b)
		for i := 0; b.Loop(); i++ {
			tt.Advance(16 * time.Millisecond)
			tt.MoveTo(pt(600+float32(i%200), 400+float32(i%150)))
		}
	})
}
