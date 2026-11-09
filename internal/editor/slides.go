package editor

// slides.go: presentation support (SLIDE-01) — top-level frames are
// slides in document order; presentation mode navigates them
// full-canvas; export writes the slides as one PDF with a frame-sized
// page each (export_batch.go) or as a ZIP of PNGs.

import (
	"archive/zip"
	"fmt"
	"image"
	"image/png"
	"os"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// slides returns top-level frames in document order — the slide list.
func (s *session) slides() []*pen.Expanded {
	var out []*pen.Expanded
	for _, e := range s.roots {
		if e.Node.Type == "frame" {
			out = append(out, e)
		}
	}
	return out
}

// presentIndex is -1 when not presenting.
func (s *session) presenting() bool { return s.presentIdx >= 0 }

// startPresent enters presentation mode on the selected slide (or the
// first one).
func (s *session) startPresent() {
	sl := s.slides()
	if len(sl) == 0 {
		s.status = "No top-level frames to present"
		return
	}
	s.presentIdx = 0
	if len(s.sel) == 1 {
		for i, e := range sl {
			if s.pathOf(e) == s.sel[0] {
				s.presentIdx = i
				break
			}
		}
	}
}

// presentNav moves ±1 through slides; Esc exits (handled by caller).
func (s *session) presentNav(d int) {
	sl := s.slides()
	if len(sl) == 0 {
		s.presentIdx = -1
		return
	}
	s.presentIdx += d
	if s.presentIdx < 0 {
		s.presentIdx = 0
	}
	if s.presentIdx >= len(sl) {
		s.presentIdx = -1 // past the end exits, like the reference
	}
}

// presentSlide returns the slide being presented, for the canvas draw.
func (s *session) presentSlide() *pen.Expanded {
	sl := s.slides()
	if s.presentIdx < 0 || s.presentIdx >= len(sl) {
		return nil
	}
	return sl[s.presentIdx]
}

// ExportSlides renders every top-level frame at scale into one ZIP of
// frame-named PNGs (SLIDE-01 all-slides export).
func (s *session) ExportSlides(path string, scale float64) error {
	sl := s.slides()
	if len(sl) == 0 {
		return fmt.Errorf("no slides to export")
	}
	if scale <= 0 {
		scale = 2
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	for i, e := range sl {
		b, ok := s.boxes[e]
		if !ok {
			continue
		}
		img := s.renderNode(e, b, scale)
		if img == nil {
			continue
		}
		img = onWhite(img) // a slide is a full page
		name := e.Node.Str("name")
		if name == "" {
			name = e.Node.ID
		}
		w, err := zw.Create(fmt.Sprintf("%02d-%s.png", i+1, name))
		if err != nil {
			return err
		}
		if err := png.Encode(w, img); err != nil {
			return err
		}
	}
	return nil
}

// renderNode draws one expanded subtree at scale into an image with a
// transparent backdrop.
func (s *session) renderNode(e *pen.Expanded, b pen.Rect, scale float64) *image.RGBA {
	// Painting measures text with the offscreen painter; later layout keeps the editor's measurer.
	defer func(prev pen.Measurer) { pen.TextMeasure = prev }(pen.TextMeasure)
	return ui.Render(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Column(c).Width(float32(b.W * scale)).Height(float32(b.H * scale)).Clip().
			Draw(func(p *ui.Painter, r ui.Rect) {
				pen.TextMeasure = canvasMeasurer{p}
				p.Transform(
					ui.Scaling(float32(scale), float32(scale)).
						Then(ui.Translation(float32(-b.X*scale), float32(-b.Y*scale))), 0, 0,
					func() { renderDocument(s.doc, p, s.boxes, []*pen.Expanded{e}, canvasMeasurer{p}, s.images, scale) })
			})
	}, int(b.W*scale), int(b.H*scale), 1)
}
