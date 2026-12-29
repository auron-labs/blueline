package session

// export.go: PNG/JPEG/WEBP/PDF/SVG export of the selection or the whole
// document. Pictures render through the canvas's own layout and paint pipeline.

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
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// forExport is the session an export reads: s, or, while screens are shown at
// all their sizes, a copy of it showing each at the size being edited, where
// the screen sits.
func (s *Session) forExport() *Session {
	if s.Doc.ShowsOneSizeEach() {
		return s
	}
	doc := s.Doc.Clone()
	doc.ShowOneSizeEach()
	view := New(doc)
	view.meas, view.images, view.HTMLFiles = s.meas, s.images, s.HTMLFiles
	view.Sel, view.Enter = slices.Clone(s.Sel), s.Enter
	view.InvalidateLayout()
	return view
}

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
// boxes come from the session's own layout. While the app has a window, call it
// on the main thread, as anything that paints: a headless window shares the
// UI's state with the real ones, and nothing locks that.
func RenderOffscreen(w, h float64, bg style.Color, draw func(p *ui.Painter, r ui.Rect)) *image.RGBA {
	o := borrowOffscreen()
	defer o.giveBack()
	o.paint(w, h, bg, draw)
	return o.image()
}

// idleOffscreens are windows between renders, kept because a new one shapes
// all its text again.
var idleOffscreens = make(chan *offscreen, maxWindows)

func borrowOffscreen() *offscreen {
	select {
	case o := <-idleOffscreens:
		return o
	default:
		return new(offscreen)
	}
}

// giveBack makes o available to later renders. The caller is done with it.
func (o *offscreen) giveBack() {
	if o.t == nil {
		return
	}
	// The window holds on to the images of its last picture.
	o.paint(1, 1, style.Transparent, func(*ui.Painter, ui.Rect) {})
	select {
	case idleOffscreens <- o:
	default:
		offscreenRenderMu.Lock()
		defer offscreenRenderMu.Unlock()
		o.t.Close()
	}
}

// offscreen renders pictures one after another in one headless window: paint
// records a picture and image makes its pixels. Every offscreen's paints take
// turns, but image reads only its own window, so it may run while others
// paint. Its text engine keeps what it shaped, so the pages of an export that repeat
// labels and components shape them once; a window of its own each would
// start cold, and shaping is most of painting a page of text. The zero value
// is ready to use.
type offscreen struct {
	t      *ui.Tester
	w, h   *ui.Signal[float32]
	bg     *ui.Signal[style.Color]
	canvas ui.Element
	draw   func(p *ui.Painter, r ui.Rect)
}

// paint draws a w by h picture over the background colour bg, as
// RenderOffscreen does. It renders one frame at scale 1 with a Tester rather
// than ui.Render, which renders a second, identical frame after setting the
// scale: painting a large document twice.
func (o *offscreen) paint(w, h float64, bg style.Color, draw func(p *ui.Painter, r ui.Rect)) {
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
		// In an event handler these would wait for it to return.
		ui.Flush()
		o.canvas.Repaint()
		o.t.Resize(float32(int(w)), float32(int(h))) // renders a frame
	}
}

// image is the picture painted last.
func (o *offscreen) image() *image.RGBA { return o.t.Image() }

// maxWindows is how many pictures of an export are in memory at once.
const maxWindows = 4

// renderEach paints n pictures in turn, paint painting picture i in o, and
// hands each to done as pixels. Making the pixels and done take longer than
// painting, so they run at once for several pictures, in any order. paint
// reports false for no picture.
func renderEach(n int, paint func(o *offscreen, i int) (bool, error), done func(i int, img *image.RGBA) error) error {
	windows := make(chan *offscreen, maxWindows)
	for range min(n, maxWindows, runtime.GOMAXPROCS(0)) {
		windows <- borrowOffscreen()
	}
	defer func() {
		close(windows)
		for o := range windows {
			o.giveBack()
		}
	}()
	errs := make([]error, n)
	var failed atomic.Bool
	var wg sync.WaitGroup
	for i := 0; i < n && !failed.Load(); i++ {
		o := <-windows
		painted, err := paint(o, i)
		if err != nil {
			errs[i] = err
			windows <- o
			break
		}
		if !painted {
			windows <- o
			continue
		}
		wg.Go(func() {
			if errs[i] = done(i, o.image()); errs[i] != nil {
				failed.Store(true)
			}
			windows <- o
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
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
	width, height := int(box.W*scale), int(box.H*scale)
	if rows := (height + maxWindows - 1) / maxWindows; width*rows >= minBandPixels {
		whole := image.NewRGBA(image.Rect(0, 0, width, height))
		err := s.renderBands(box, scale, rows, func(i int, band *image.RGBA) error {
			copy(whole.Pix[i*rows*whole.Stride:], band.Pix)
			return nil
		})
		if err == nil {
			return whole
		}
	}
	o := borrowOffscreen()
	defer o.giveBack()
	s.paintRegion(o, box, scale, s.Layout().Roots, true, s.extents)
	return o.image()
}

// renderBands paints the document region box at scale in bands of rows pixel
// rows and hands each to done, several at once and in any order. It returns
// errWhole when a layer cannot be painted in parts.
func (s *Session) renderBands(box ble.Rect, scale float64, rows int, done func(i int, band *image.RGBA) error) error {
	height := int(box.H * scale)
	laid := s.Layout()
	return renderEach((height+rows-1)/rows, func(o *offscreen, i int) (bool, error) {
		y, h := i*rows, min(rows, height-i*rows)
		region := ble.Rect{X: box.X, Y: box.Y + float64(y)/scale, W: box.W, H: float64(h) / scale}
		apart := true
		o.paint(box.W*scale, float64(h), style.Transparent, func(p *ui.Painter, _ ui.Rect) {
			apart = render.DrawBand(s.Doc, p, laid.Boxes, laid.Roots, render.Measurer{Painter: p}, s.images, region, scale, s.extents)
		})
		if !apart {
			return false, errWhole
		}
		return true, nil
	}, done)
}

// paintRegion paints roots with o over a transparent backdrop as a picture of
// the document region box at scale. The scale is baked into the geometry rather than set as a painter
// transform, which would rasterise every shape through the slow transformed
// path (render.DrawRegion).
func (s *Session) paintRegion(o *offscreen, box ble.Rect, scale float64, roots []*ble.Expanded, cull bool, extents *render.Extents) {
	laid := s.Layout()
	o.paint(box.W*scale, box.H*scale, style.Transparent, func(p *ui.Painter, _ ui.Rect) {
		render.DrawRegion(s.Doc, p, laid.Boxes, roots, render.Measurer{Painter: p}, s.images, box, scale, cull, extents)
	})
}

// bandPixels is about how many pixels of an export are painted at a time:
// enough that going through the layers again for each band costs little. Tests
// set it.
var bandPixels = 8 << 20

// minBandPixels is how large a band of a single picture must be to be worth
// a window of its own. Tests set it.
var minBandPixels = 1 << 20

// errWhole says a picture cannot be painted in bands.
var errWhole = errors.New("picture must be painted whole")

// encodeSelection paints the selection (or the whole document) at scale and
// encodes it with the encoder newEncoder returns for that many bands of a
// picture that large.
func (s *Session) encodeSelection(w io.Writer, scale float64, newEncoder func(width, height, bands int) imageenc.BandEncoder) error {
	box := s.exportBox()
	if box.W <= 0 || box.H <= 0 {
		return errors.New("nothing to export")
	}
	width, height := int(box.W*scale), int(box.H*scale)
	unit := newEncoder(width, height, 0).Unit()
	rows := (max(1, bandPixels/max(width, 1)) + unit - 1) / unit * unit
	if n := (height + rows - 1) / rows; n > 1 {
		enc := newEncoder(width, height, n)
		err := s.renderBands(box, scale, rows, enc.Add)
		if err == nil {
			return enc.Finish(w)
		}
		if !errors.Is(err, errWhole) {
			return err
		}
	}
	return imageenc.EncodeWhole(w, s.renderRegion(box, scale), newEncoder(width, height, 1))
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
	s = s.forExport()
	var buf bytes.Buffer
	err := s.encodeSelection(&buf, scale, imageenc.NewPNGEncoder)
	if err != nil {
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
func (s *Session) ExportFile(path string, scale float64) ([]string, error) {
	return s.Export(path, FormatOf(path), scale)
}

// Export writes the selection, or the whole document, to path as format:
// svg, or a picture at scale as png, jpg, jpeg, webp or pdf (anything else
// is PNG). For svg it returns what the file does not hold as the canvas shows
// it (markup.SVG).
func (s *Session) Export(path, format string, scale float64) (unsupported []string, err error) {
	s = s.forExport()
	if format == "svg" {
		box, roots := s.exportBox(), s.selectionRoots()
		// Selected layers are shown with their shadows; a whole design covers
		// what its picture does.
		if _, selected := s.SelBox(); selected {
			for _, e := range roots {
				box = s.shadowedBox(e, box)
			}
		}
		svg, unsupported := markup.SVG(s.markupSource(box, roots))
		return unsupported, writeExport(path, []byte(svg))
	}
	scale = exportScale(scale)
	var buf bytes.Buffer
	if format == "webp" {
		var img *image.RGBA
		if img, err = s.renderSelection(scale); err == nil {
			err = imageenc.Encode(&buf, img, format)
		}
	} else {
		err = s.encodeSelection(&buf, scale, func(w, h, bands int) imageenc.BandEncoder {
			switch format {
			case "pdf":
				box := s.exportBox()
				return imageenc.NewPDFEncoder(w, h, box.W, box.H, bands)
			case "jpg", "jpeg":
				return imageenc.NewJPEGEncoder(w, h, imageenc.JPEGQuality, bands)
			}
			return imageenc.NewPNGEncoder(w, h, bands)
		})
	}
	if err != nil {
		return nil, err
	}
	return nil, writeExport(path, buf.Bytes())
}

func exportScale(scale float64) float64 {
	if scale <= 0 {
		return 2
	}
	return scale
}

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
