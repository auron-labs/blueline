package editor

import (
	"blueline/internal/ble"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDroppingAnImageOnAnEmptyPictureSlotFillsIt(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	if err := a.cv.WS.Edit("Make slot", func(d *ble.Document) error {
		d.Find("b").Set("blueline", map[string]any{"picture": "Loaf on a floured board"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.cv.InvalidateLayout()

	rightClickB(t, tt, a, r)
	if !tt.HasText("Choose picture…") {
		t.Fatalf("slot menu lacks Choose picture: %v", tt.Texts())
	}

	src := filepath.Join(t.TempDir(), "loaf.png")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	box := a.cv.layout().Boxes.At(a.cv.FindPath("one/b"))
	p := a.cv.toScreen(ble.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
	layers := len(a.cv.Doc.Children)
	a.dropImage(src, int(r.X)+int(p.X), int(r.Y)+int(p.Y))
	b := a.cv.FindPath("one/b")
	if _, empty := a.cv.Doc.EmptyPictureSlot(b.Node, a.cv.Doc.ThemeAt(b)); empty {
		t.Fatalf("slot still empty after the drop, fill %v, status %q", b.Node.Value("fill"), a.cv.Status)
	}
	if len(a.cv.Doc.Children) != layers {
		t.Fatal("the drop also imported a new layer")
	}

	// the slot is filled, so a second drop there imports a layer instead
	a.dropImage(src, int(r.X)+int(p.X), int(r.Y)+int(p.Y))
	if len(a.cv.Doc.Children) != layers+1 {
		t.Fatalf("second drop did not import a layer: %d top-level layers", len(a.cv.Doc.Children))
	}
}
