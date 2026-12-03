package session

// slides.go: presentation support — top-level frames are
// slides in document order; presentation mode navigates them
// full-canvas; export writes the slides as one PDF with a frame-sized
// page each (export_batch.go) or as a ZIP of PNGs.

import (
	"archive/zip"
	"blueline/internal/ble"
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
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
	// A slide encodes while the next one renders, in the same window. Only
	// the rendering side reads the session.
	type slide struct {
		name string
		img  *image.RGBA // nil for a slide with no box
	}
	var o offscreen
	err := pipeline(len(sl), func(i int) (slide, error) {
		e := sl[i]
		b, ok := s.Layout().Boxes[e]
		if !ok {
			return slide{}, nil
		}
		name := e.Node.Str("name")
		if name == "" {
			name = e.Node.ID
		}
		return slide{UniqueFileName(fmt.Sprintf("%02d-%s", i+1, name), ".png", taken), s.renderNode(&o, e, b, scale)}, nil
	}, func(_ int, sd slide) error {
		if sd.img == nil {
			return nil
		}
		w, err := zw.Create(sd.name)
		if err != nil {
			return fmt.Errorf("zip entry for slide %s: %w", sd.name, err)
		}
		return encodePNG(w, onWhiteParallel(sd.img)) // a slide is a full page
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finish zip: %w", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil { //nolint:gosec // G306: exported archives are meant to be readable
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// renderNode draws one expanded subtree at scale into an image with a
// transparent backdrop, with o (nil for a window of its own).
func (s *Session) renderNode(o *offscreen, e *ble.Expanded, b ble.Rect, scale float64) *image.RGBA {
	return s.paintRegion(o, b, scale, []*ble.Expanded{e}, false)
}
