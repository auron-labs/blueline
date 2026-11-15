package session

// slides.go: presentation support — top-level frames are
// slides in document order; presentation mode navigates them
// full-canvas; export writes the slides as one PDF with a frame-sized
// page each (export_batch.go) or as a ZIP of PNGs.

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/render"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"

	"github.com/egoist/mygo/ui"
)

func (s *Session) Slides() []*ble.Expanded {
	var out []*ble.Expanded
	for _, e := range s.Layout().Roots {
		if e.Node.Type == "frame" {
			out = append(out, e)
		}
	}
	return out
}

// ExportSlides renders every top-level frame at scale into one ZIP of
// frame-named PNGs.
func (s *Session) ExportSlides(path string, scale float64) error {
	sl := s.Slides()
	if len(sl) == 0 {
		return errors.New("no slides to export")
	}
	if scale <= 0 {
		scale = 2
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	taken := map[string]bool{}
	for i, e := range sl {
		b, ok := s.Layout().Boxes[e]
		if !ok {
			continue
		}
		img := onWhite(s.renderNode(e, b, scale)) // a slide is a full page
		name := e.Node.Str("name")
		if name == "" {
			name = e.Node.ID
		}
		w, err := zw.Create(UniqueFileName(fmt.Sprintf("%02d-%s", i+1, name), ".png", taken))
		if err != nil {
			return err
		}
		if err := png.Encode(w, img); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// renderNode draws one expanded subtree at scale into an image with a
// transparent backdrop.
func (s *Session) renderNode(e *ble.Expanded, b ble.Rect, scale float64) *image.RGBA {
	return paintRegion(b, scale, func(p *ui.Painter) {
		render.Draw(s.Doc, p, s.Layout().Boxes, []*ble.Expanded{e}, render.Measurer{Painter: p}, s.images, scale)
	})
}
