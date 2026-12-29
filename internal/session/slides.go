package session

// slides.go: presentation support — top-level frames are
// slides in document order; presentation mode navigates them
// full-canvas; export writes the slides as one PDF with a frame-sized
// page each (export_batch.go) or as a ZIP of PNGs.

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/session/imageenc"
	"bytes"
	"errors"
	"fmt"
	"image"
)

// Slides returns the top-level frames of the document, the frames a deck or
// slideshow export treats as slides.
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
	s = s.forExport()
	sl := s.Slides()
	if len(sl) == 0 {
		return errors.New("no slides to export")
	}
	scale = exportScale(scale)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	taken := map[string]bool{}
	files := make([]struct {
		name string
		data bytes.Buffer
	}, len(sl))
	err := renderEach(len(sl), func(o *offscreen, i int) (bool, error) {
		e := sl[i]
		b, ok := s.Layout().Boxes.Get(e)
		if !ok {
			return false, nil
		}
		name := e.Node.Str("name")
		if name == "" {
			name = e.Node.ID
		}
		files[i].name = UniqueFileName(fmt.Sprintf("%02d-%s", i+1, name), ".png", taken)
		s.paintNode(o, e, b, scale)
		return true, nil
	}, func(i int, img *image.RGBA) error {
		return imageenc.PNG(&files[i].data, imageenc.OnWhite(img)) // a slide is a full page
	})
	if err != nil {
		return err
	}
	for i := range files {
		if files[i].name == "" {
			continue // a slide with no box
		}
		w, err := zw.Create(files[i].name)
		if err != nil {
			return fmt.Errorf("zip entry for slide %s: %w", files[i].name, err)
		}
		if _, err := files[i].data.WriteTo(w); err != nil {
			return fmt.Errorf("write slide %s: %w", files[i].name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finish zip: %w", err)
	}
	return writeExport(path, buf.Bytes())
}

// paintNode draws one expanded subtree at scale with o over a transparent
// backdrop.
func (s *Session) paintNode(o *offscreen, e *ble.Expanded, b ble.Rect, scale float64) {
	s.paintRegion(o, b, scale, []*ble.Expanded{e}, false, nil)
}
