package session

// export.go: PNG/JPEG/WEBP/PDF/SVG/HTML export of the selection or the whole
// document, rendering through the real layout+paint pipeline.

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"blueline/internal/render"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/HugoSmits86/nativewebp"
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
	if err := encodePNG(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportImage renders the selection to a PNG, JPEG, WEBP or PDF file at
// scale, chosen by the file extension.
func (s *Session) ExportImage(path string, scale float64) error {
	return s.ExportImageAs(path, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."), scale)
}

// ExportImageAs renders the selection to path as format (png, jpg, jpeg,
// webp or pdf; anything else is PNG) at scale.
func (s *Session) ExportImageAs(path, format string, scale float64) error {
	if scale <= 0 {
		scale = 2
	}
	img, err := s.renderSelection(scale)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if format == "pdf" {
		box := s.exportBox()
		err = writePDF(&buf, []pdfPage{newPDFPage(img, box.W, box.H)})
	} else {
		err = encodeImage(&buf, img, format)
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil { //nolint:gosec // G306: exported images are meant to be readable
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// onWhite composites img over opaque white, for formats and consumers
// without alpha.
func onWhite(img image.Image) *image.RGBA {
	b := img.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, b, img, b.Min, draw.Over)
	return dst
}

// encodeImage encodes img as jpg/jpeg (flattened on white), webp (lossless)
// or, by default, PNG; the last two keep alpha.
func encodeImage(w io.Writer, img image.Image, format string) error {
	rgba, isRGBA := img.(*image.RGBA)
	switch format {
	case "jpg", "jpeg":
		if isRGBA {
			return encodeJPEG(w, rgba, 92)
		}
		if err := jpeg.Encode(w, onWhite(img), &jpeg.Options{Quality: 92}); err != nil {
			return fmt.Errorf("encode JPEG: %w", err)
		}
		return nil
	case "webp":
		if err := nativewebp.Encode(w, img, nil); err != nil {
			return fmt.Errorf("encode WebP: %w", err)
		}
		return nil
	}
	if isRGBA {
		return encodePNG(w, rgba)
	}
	if err := png.Encode(w, img); err != nil {
		return fmt.Errorf("encode PNG: %w", err)
	}
	return nil
}

// ExportSVG writes the selection (or the whole document) as an SVG file.
func (s *Session) ExportSVG(path string) error {
	box, roots := s.exportBox(), s.Layout().Roots
	if err := os.WriteFile(path, []byte(markup.SVG(s.markupSource(box, roots))), 0o644); err != nil { //nolint:gosec // G306: exported files are meant to be readable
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
