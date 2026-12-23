package editor

import (
	"archive/zip"
	"blueline/internal/ble"
	"fmt"
	"path/filepath"
	"testing"
)

// TestSlides covers slide ordering, presentation nav/exit,
// and ZIP export.
func TestSlides(t *testing.T) {
	d := ble.NewDocument()
	d.SetDir(t.TempDir())
	for i := range 2 {
		d.AddChild(nil, ble.NewNode(fmt.Sprintf("f%d", i), "frame", map[string]any{
			"name": fmt.Sprintf("Slide %d", i), "x": float64(i * 200), "y": 0.0, "width": 100.0, "height": 100.0,
		}))
	}
	d.AddChild(nil, ble.NewNode("notaslide", "rectangle", map[string]any{"x": 0.0, "y": 0.0, "width": 5.0, "height": 5.0}))
	s := newCanvas(d)
	if len(s.Slides()) != 2 {
		t.Fatalf("slides=%d", len(s.Slides()))
	}
	s.startPresent()
	if !s.present.active() || s.presentSlide().Node.ID != "f0" {
		t.Fatal("present start")
	}
	s.presentNav(1)
	if s.presentSlide().Node.ID != "f1" {
		t.Fatal("nav")
	}
	s.presentNav(1)
	if s.present.active() {
		t.Fatal("should have exited")
	}
	out := filepath.Join(t.TempDir(), "slides.zip")
	if err := s.ExportSlides(out, 1); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("zip entries=%d", len(zr.File))
	}
}
