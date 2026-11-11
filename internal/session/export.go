package session

// export.go: PNG/JPEG/WEBP/PDF/SVG/HTML export of the selection or the whole
// document, rendering through the real layout+paint pipeline.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"maquette/internal/markup"
	"maquette/internal/mqt"
	"maquette/internal/render"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/HugoSmits86/nativewebp"
	"github.com/egoist/mygo/ui"
)

// exportBox returns the selection's union box (whole doc when nothing is
// selected) plus its expanded roots.
func (s *Session) exportBox() (mqt.Rect, []*mqt.Expanded) {
	if b, ok := s.SelBox(); ok {
		return b, s.Layout().Roots
	}
	return s.documentBox(), s.Layout().Roots
}

func (s *Session) documentBox() mqt.Rect {
	b, _ := s.Layout().Bounds()
	return b
}

// RenderOffscreen draws into a w by h image over the background colour bg.
// Painting measures text with the offscreen painter, which lays out nothing:
// boxes come from the session's own layout.
func RenderOffscreen(w, h float64, bg ui.Color, draw func(p *ui.Painter, r ui.Rect)) *image.RGBA {
	return ui.Render(func(c *ui.Context) {
		c.Root().Background(bg)
		ui.Column(c).Width(float32(w)).Height(float32(h)).Clip().Draw(draw)
	}, int(w), int(h), 1)
}

// paintRegion paints the document region box at scale with a transparent
// backdrop (premultiplied, as image.RGBA is); paint draws the document in
// its own coordinates.
func paintRegion(box mqt.Rect, scale float64, paint func(p *ui.Painter)) *image.RGBA {
	return RenderOffscreen(box.W*scale, box.H*scale, ui.Transparent, func(p *ui.Painter, _ ui.Rect) {
		p.Transform(
			ui.Scaling(float32(scale), float32(scale)).
				Then(ui.Translation(float32(-box.X*scale), float32(-box.Y*scale))), 0, 0,
			func() { paint(p) })
	})
}

func (s *Session) renderRegion(box mqt.Rect, scale float64) *image.RGBA {
	return paintRegion(box, scale, func(p *ui.Painter) {
		render.DrawVisible(s.Doc, p, s.Layout().Boxes, s.Layout().Roots, render.Measurer{Painter: p}, s.images, scale, &box)
	})
}

func (s *Session) renderSelection(scale float64) (*image.RGBA, error) {
	box, _ := s.exportBox()
	if box.W <= 0 || box.H <= 0 {
		return nil, errors.New("nothing to export")
	}
	return s.renderRegion(box, scale), nil
}

func (s *Session) SelectionPNG(scale float64) ([]byte, error) {
	img, err := s.renderSelection(scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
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
		box, _ := s.exportBox()
		err = writePDF(&buf, []pdfPage{{img: img, w: box.W, h: box.H}})
	} else {
		err = encodeImage(&buf, img, format)
	}
	if err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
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
	switch format {
	case "jpg", "jpeg":
		return jpeg.Encode(w, onWhite(img), &jpeg.Options{Quality: 92})
	case "webp":
		return nativewebp.Encode(w, img, nil)
	}
	return png.Encode(w, img)
}

func (s *Session) ExportSVG(path string) error {
	box, roots := s.exportBox()
	return os.WriteFile(path, []byte(markup.SVG(s.markupSource(box, roots))), 0o644)
}

// selectionRoots is the selected layers without those nested inside another
// selected layer, or every top-level layer when nothing is selected.
func (s *Session) selectionRoots() []*mqt.Expanded {
	sel := s.SelectionNodes()
	if len(sel) == 0 {
		return s.Layout().Roots
	}
	picked := map[*mqt.Expanded]bool{}
	for _, e := range sel {
		picked[e] = true
	}
	var out []*mqt.Expanded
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

// ImportCSSVariables reads `--name: value` declarations (from a :root
// block or plain list) into document variables — requested code→design
// token sync.
func (s *Session) ImportCSSVariables(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	re := cssVarRe
	m := re.FindAllStringSubmatch(string(data), -1)
	if len(m) == 0 {
		return fmt.Errorf("no --custom properties in %s", path)
	}
	return s.WS.Edit("Import CSS variables", func(d *mqt.Document) error {
		if d.Variables == nil {
			d.Variables = map[string]*mqt.Variable{}
		}
		for _, mm := range m {
			name, val := mm[1], strings.TrimSpace(mm[2])
			switch {
			case strings.HasSuffix(val, "px"):
				f, _ := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 64)
				d.Variables[name] = &mqt.Variable{Type: "number", Value: f}
			case val == "true" || val == "false":
				d.Variables[name] = &mqt.Variable{Type: "boolean", Value: val == "true"}
			case strings.HasPrefix(val, "#") || strings.HasPrefix(val, "rgb"):
				if c := cssColor(val); c != "" {
					d.Variables[name] = &mqt.Variable{Type: "color", Value: c}
				} else {
					d.Variables[name] = &mqt.Variable{Type: "string", Value: val}
				}
			default:
				if f, err := strconv.ParseFloat(val, 64); err == nil {
					d.Variables[name] = &mqt.Variable{Type: "number", Value: f}
				} else {
					d.Variables[name] = &mqt.Variable{Type: "string", Value: val}
				}
			}
		}
		return nil
	})
}

var cssVarRe = regexp.MustCompile(`--([A-Za-z0-9_-]+)\s*:\s*([^;}]+)`)

// cssColor converts "rgb(r,g,b)"/"rgba(r,g,b,a)"/"#hex" to the
// document's #RRGGBB(AA) convention, "" for transparent.
func cssColor(c string) string {
	c = strings.TrimSpace(c)
	if c == "" || c == "transparent" {
		return ""
	}
	if strings.HasPrefix(c, "#") {
		return strings.ToUpper(c)
	}
	var r, g, b, a int
	a = 255
	if strings.HasPrefix(c, "rgba(") {
		var af float64
		if _, err := fmt.Sscanf(c, "rgba(%d,%d,%d,%g)", &r, &g, &b, &af); err == nil {
			a = int(af * 255)
		}
	} else if _, err := fmt.Sscanf(c, "rgb(%d,%d,%d)", &r, &g, &b); err != nil {
		return ""
	}
	if a == 0 {
		return ""
	}
	if a < 255 {
		return fmt.Sprintf("#%02X%02X%02X%02X", r, g, b, a)
	}
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}
