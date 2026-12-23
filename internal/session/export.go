package session

// export.go: PNG/JPEG/WEBP/PDF/SVG/HTML export of the selection or the whole
// document, rendering through the real layout+paint pipeline.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/markup"
	"blueline/internal/render"
	"blueline/internal/session/imageenc"
	"bytes"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// exportBox returns the selection's union box, or the whole document's when
// nothing is selected.
func (s *Session) exportBox() ble.Rect {
	if b, ok := s.SelBox(); ok {
		return b
	}
	return s.documentBox()
}

func (s *Session) documentBox() ble.Rect {
	b, _ := s.Layout().Bounds()
	return b
}

var offscreenRenderMu sync.Mutex

// RenderOffscreen draws into a w by h image over the background colour bg.
// Painting measures text with the offscreen painter, which lays out nothing:
// boxes come from the session's own layout.
func RenderOffscreen(w, h float64, bg style.Color, draw func(p *ui.Painter, r ui.Rect)) *image.RGBA {
	return new(offscreen).render(w, h, bg, draw)
}

// offscreen renders pictures one after another in one headless window. Its
// text engine keeps what it shaped, so the pages of an export that repeat
// labels and components shape them once; a window of its own each would
// start cold, and shaping is most of painting a page of text. The zero value
// is ready to use; it holds its last picture's memory until dropped.
type offscreen struct {
	t      *ui.Tester
	w, h   *ui.Signal[float32]
	bg     *ui.Signal[style.Color]
	canvas ui.Element
	draw   func(p *ui.Painter, r ui.Rect)
}

// render draws into a w by h image over the background colour bg, as
// RenderOffscreen does. It renders one frame at scale 1 with a Tester rather
// than ui.Render, which renders a second, identical frame after setting the
// scale: painting a large document twice.
func (o *offscreen) render(w, h float64, bg style.Color, draw func(p *ui.Painter, r ui.Rect)) *image.RGBA {
	offscreenRenderMu.Lock()
	defer offscreenRenderMu.Unlock()
	o.draw = draw
	defer func() { o.draw = nil }()
	if o.t == nil {
		o.w, o.h, o.bg = ui.NewSignal(float32(w)), ui.NewSignal(float32(h)), ui.NewSignal(bg)
		o.t = ui.NewTester(o.view, float32(int(w)), float32(int(h)))
	} else {
		o.w.Set(float32(w))
		o.h.Set(float32(h))
		o.bg.Set(bg)
		o.canvas.Repaint()
		o.t.Resize(float32(int(w)), float32(int(h))) // renders a frame
	}
	return o.t.Image()
}

func (o *offscreen) view() {
	ui.Current().Root().Style(style.Background(o.bg))
	ui.Column().Style(style.Width(o.w), style.Height(o.h), style.Overflow(style.Clip)).Ref(&o.canvas).Draw(func(p *ui.Painter, r ui.Rect) {
		if o.draw != nil {
			o.draw(p, r)
		}
	})
}

// renderRegion paints the document region box at scale with a transparent
// backdrop (premultiplied, as image.RGBA is), leaving out the layers outside
// it.
func (s *Session) renderRegion(box ble.Rect, scale float64) *image.RGBA {
	return s.paintRegion(nil, box, scale, s.Layout().Roots, true)
}

// paintRegion paints roots over a transparent backdrop into an image of the
// document region box at scale, with o, or a window of its own when o is
// nil. The scale is baked into the geometry rather than set as a painter
// transform, which would rasterise every shape through the slow transformed
// path (render.DrawRegion).
func (s *Session) paintRegion(o *offscreen, box ble.Rect, scale float64, roots []*ble.Expanded, cull bool) *image.RGBA {
	if o == nil {
		o = new(offscreen)
	}
	laid := s.Layout()
	return o.render(box.W*scale, box.H*scale, style.Transparent, func(p *ui.Painter, _ ui.Rect) {
		render.DrawRegion(s.Doc, p, laid.Boxes, roots, render.Measurer{Painter: p}, s.images, box, scale, cull)
	})
}

func (s *Session) renderSelection(scale float64) (*image.RGBA, error) {
	box := s.exportBox()
	if box.W <= 0 || box.H <= 0 {
		return nil, errors.New("nothing to export")
	}
	return s.renderRegion(box, scale), nil
}

// SelectionPNG renders the selection (or the whole document) to PNG bytes at
// scale.
func (s *Session) SelectionPNG(scale float64) ([]byte, error) {
	img, err := s.renderSelection(scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := imageenc.PNG(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// FormatOf is the export format a file name asks for: its extension in
// lower case, without the dot.
func FormatOf(path string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}

// ExportFile is Export in the format path's extension names.
func (s *Session) ExportFile(path string, scale float64) error {
	return s.Export(path, FormatOf(path), scale)
}

// Export writes the selection, or the whole document, to path as format:
// svg, or a picture at scale as png, jpg, jpeg, webp or pdf (anything else
// is PNG).
func (s *Session) Export(path, format string, scale float64) error {
	if format == "svg" {
		return writeExport(path, []byte(markup.SVG(s.markupSource(s.exportBox(), s.selectionRoots()))))
	}
	img, err := s.renderSelection(exportScale(scale))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if format == "pdf" {
		box := s.exportBox()
		err = imageenc.PDF(&buf, []imageenc.Page{imageenc.NewPage(img, box.W, box.H)})
	} else {
		err = imageenc.Encode(&buf, img, format)
	}
	if err != nil {
		return err
	}
	return writeExport(path, buf.Bytes())
}

// exportScale is scale, or 2 when none is given.
func exportScale(scale float64) float64 {
	if scale <= 0 {
		return 2
	}
	return scale
}

// writeExport replaces path with an export's data.
func writeExport(path string, data []byte) error {
	if err := atomicfile.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// selectionRoots is the selected layers without those nested inside another
// selected layer, or every top-level layer when nothing is selected.
func (s *Session) selectionRoots() []*ble.Expanded {
	sel := s.SelectionNodes()
	if len(sel) == 0 {
		return s.Layout().Roots
	}
	picked := map[*ble.Expanded]bool{}
	for _, e := range sel {
		picked[e] = true
	}
	var out []*ble.Expanded
	for _, e := range sel {
		nested := false
		for p := e.Parent; p != nil; p = p.Parent {
			nested = nested || picked[p]
		}
		if !nested {
			out = append(out, e)
		}
	}
	return out
}
