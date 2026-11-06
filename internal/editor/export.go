package editor

// export.go: PNG/JPEG/WEBP/PDF/SVG/HTML export of the selection or the whole
// document, rendering through the real layout+paint pipeline (IO-04/05).

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/HugoSmits86/nativewebp"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// exportBox returns the selection's union box (whole doc when nothing is
// selected) plus its expanded roots.
func (s *session) exportBox() (pen.Rect, []*pen.Expanded) {
	s.refresh()
	if b, ok := s.selBox(); ok {
		return b, s.roots
	}
	return s.documentBox(), s.roots
}

// documentBox is the union of the top-level nodes' boxes; call refresh first.
func (s *session) documentBox() pen.Rect {
	var u pen.Rect
	first := true
	for _, e := range s.roots {
		if b, ok := s.boxes[e]; ok {
			if first {
				u, first = b, false
			} else {
				u = union(u, b)
			}
		}
	}
	return u
}

// renderRegion paints the document region box at scale; call refresh first.
func (s *session) renderRegion(box pen.Rect, scale float64) *image.RGBA {
	// Painting measures text with the offscreen painter; later layout keeps the editor's measurer.
	defer func(prev pen.Measurer) { pen.TextMeasure = prev }(pen.TextMeasure)
	return ui.Render(func(c *ui.Context) {
		ui.Column(c).Width(float32(box.W * scale)).Height(float32(box.H * scale)).Clip().
			Draw(func(p *ui.Painter, r ui.Rect) {
				pen.TextMeasure = canvasMeasurer{p}
				p.Transform(
					ui.Scaling(float32(scale), float32(scale)).
						Then(ui.Translation(float32(-box.X*scale), float32(-box.Y*scale))), 0, 0,
					func() { renderDocument(s.doc, p, s.boxes, s.roots, canvasMeasurer{p}, s.images, scale) })
			})
	}, int(box.W*scale), int(box.H*scale), 1)
}

// renderSelection paints the selection (the whole document when nothing is
// selected) at scale.
func (s *session) renderSelection(scale float64) (*image.RGBA, error) {
	box, _ := s.exportBox()
	if box.W <= 0 || box.H <= 0 {
		return nil, fmt.Errorf("nothing to export")
	}
	return s.renderRegion(box, scale), nil
}

// selectionPNG encodes the selection as PNG bytes at scale.
func (s *session) selectionPNG(scale float64) ([]byte, error) {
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
func (s *session) ExportImage(path string, scale float64) error {
	return s.exportImageAs(path, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."), scale)
}

// exportImageAs renders the selection to path as format (png, jpg, jpeg,
// webp or pdf; anything else is PNG) at scale.
func (s *session) exportImageAs(path, format string, scale float64) error {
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

// encodeImage encodes img as jpg/jpeg, webp (lossless) or, by default, PNG.
func encodeImage(w io.Writer, img image.Image, format string) error {
	switch format {
	case "jpg", "jpeg":
		return jpeg.Encode(w, img, &jpeg.Options{Quality: 92})
	case "webp":
		return nativewebp.Encode(w, img, nil)
	}
	return png.Encode(w, img)
}

// ExportSVG writes the selection as an SVG file.
func (s *session) ExportSVG(path string) error {
	box, roots := s.exportBox()
	return os.WriteFile(path, []byte(s.svgDocument(box, roots)), 0644)
}

// svgDocument draws roots (and their descendants) inside box.
func (s *session) svgDocument(box pen.Rect, roots []*pen.Expanded) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%g %g %g %g" width="%g" height="%g">`,
		box.X, box.Y, box.W, box.H, box.W, box.H)
	b.WriteByte('\n')
	var emit func(list []*pen.Expanded)
	emit = func(list []*pen.Expanded) {
		for _, e := range list {
			r, ok := s.boxes[e]
			if !ok {
				continue
			}
			if en, ok := s.doc.EvalBool(e.Node, "enabled", s.doc.ThemeAt(e)); ok && !en {
				continue
			}
			s.svgNode(&b, e, r)
			emit(e.Children)
		}
	}
	emit(roots)
	b.WriteString("</svg>\n")
	return b.String()
}

// svgNode emits one node's primitive shape.
func (s *session) svgNode(b *strings.Builder, e *pen.Expanded, r pen.Rect) {
	n := e.Node
	t := s.doc.ThemeAt(e)
	fill := "none"
	if c, ok := evalColor(s.doc, n.Props["fill"], t); ok {
		fill = svgColor(c)
	}
	stroke := ""
	if c, ok := evalColor(s.doc, n.Props["stroke"], t); ok {
		w, _ := s.doc.EvalNum(n, "strokeWidth", t)
		stroke = fmt.Sprintf(` stroke="%s" stroke-width="%g"`, svgColor(c), max64(w, 0.5))
	}
	op := ""
	if o, ok := s.doc.EvalNum(n, "opacity", t); ok && o < 1 {
		op = fmt.Sprintf(` opacity="%g"`, o)
	}
	switch n.Type {
	case "ellipse":
		fmt.Fprintf(b, `<ellipse cx="%g" cy="%g" rx="%g" ry="%g" fill="%s"%s%s/>`,
			r.X+r.W/2, r.Y+r.H/2, r.W/2, r.H/2, fill, stroke, op)
	case "text", "note":
		content, _ := s.doc.EvalStr(n, "content", t)
		fs, _ := s.doc.EvalNum(n, "fontSize", t)
		if fs <= 0 {
			fs = 16
		}
		if n.Type == "note" {
			fmt.Fprintf(b, `<rect x="%g" y="%g" width="%g" height="%g" rx="4" fill="#FEE484"/>`, r.X, r.Y, r.W, r.H)
		}
		fmt.Fprintf(b, `<text x="%g" y="%g" font-size="%g" fill="%s"%s>%s</text>`,
			r.X, r.Y+fs*0.85, fs, fill, op, xmlEscape(content))
	case "path":
		if geom, ok := s.doc.EvalStr(n, "geometry", t); ok {
			if g, err := parseSVGPath(geom); err == nil {
				vb := g.bounds
				sx, sy := float64(1), float64(1)
				if vb.w > 0 {
					sx = r.W / float64(vb.w)
				}
				if vb.h > 0 {
					sy = r.H / float64(vb.h)
				}
				fmt.Fprintf(b, `<path d="%s" fill="%s"%s%s transform="translate(%g %g) scale(%g %g)"/>`,
					geom, fill, stroke, op, r.X-float64(vb.x)*sx, r.Y-float64(vb.y)*sy, sx, sy)
			}
		}
	case "polygon":
		pts := []string{}
		sides := 5
		if c, ok := s.doc.EvalNum(n, "polygonCount", t); ok {
			sides = int(c)
		}
		for i := 0; i < sides; i++ {
			a := -1.5708 + 6.2832*float64(i)/float64(sides)
			pts = append(pts, fmt.Sprintf("%g,%g", r.X+r.W/2+r.W/2*math.Cos(a), r.Y+r.H/2+r.H/2*math.Sin(a)))
		}
		fmt.Fprintf(b, `<polygon points="%s" fill="%s"%s%s/>`, strings.Join(pts, " "), fill, stroke, op)
	default: // rect/frame/group/icon/others → rect
		rad, _ := s.doc.EvalNum(n, "cornerRadius", t)
		fmt.Fprintf(b, `<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s"%s%s/>`,
			r.X, r.Y, r.W, r.H, rad, fill, stroke, op)
	}
}

func svgColor(c ui.Color) string {
	if c.A < 255 {
		return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", c.R, c.G, c.B, float64(c.A)/255)
	}
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// ExportHTML writes a self-contained HTML+CSS version of the selection, or of
// the whole document when nothing is selected (absolute boxes; flex for
// layout containers) — IO-05.
func (s *session) ExportHTML(path string) error {
	return os.WriteFile(path, []byte(s.selectionHTML()), 0644)
}

// selectionRoots is the selected layers without those nested inside another
// selected layer, or every top-level layer when nothing is selected. Call
// refresh first.
func (s *session) selectionRoots() []*pen.Expanded {
	sel := s.selectionNodes()
	if len(sel) == 0 {
		return s.roots
	}
	picked := map[*pen.Expanded]bool{}
	for _, e := range sel {
		picked[e] = true
	}
	var out []*pen.Expanded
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

// selectionHTML renders the selection as a self-contained HTML document.
func (s *session) selectionHTML() string {
	box, _ := s.exportBox()
	roots := s.selectionRoots()
	var b strings.Builder
	b.WriteString(`<!doctype html><meta charset="utf-8"><title>penpoc export</title>`)
	// IO-06: document variables export as CSS custom properties so the
	// generated markup can sync tokens with code.
	var vars []string
	for name, v := range s.doc.Variables {
		vars = append(vars, fmt.Sprintf("--%s:%s", name, cssVarValue(v)))
	}
	sort.Strings(vars)
	b.WriteString("<style>:root{" + strings.Join(vars, ";") + "}.n{position:absolute;box-sizing:border-box}</style>")
	fmt.Fprintf(&b, `<div style="position:relative;width:%gpx;height:%gpx">`, box.W, box.H)
	// Boxes are document coordinates; each div is positioned inside its parent.
	var emit func(list []*pen.Expanded, origin pen.Rect)
	emit = func(list []*pen.Expanded, origin pen.Rect) {
		for _, e := range list {
			r, ok := s.boxes[e]
			if !ok {
				continue
			}
			n := e.Node
			t := s.doc.ThemeAt(e)
			css := fmt.Sprintf("left:%gpx;top:%gpx;width:%gpx;height:%gpx;", r.X-origin.X, r.Y-origin.Y, r.W, r.H)
			if c, ok := evalColor(s.doc, n.Props["fill"], t); ok && n.Type != "text" {
				css += "background:" + svgColor(c) + ";"
			}
			if rad, ok := s.doc.EvalNum(n, "cornerRadius", t); ok {
				css += fmt.Sprintf("border-radius:%gpx;", rad)
			}
			if lay, _ := s.doc.EvalStr(n, "layout", t); lay == "horizontal" || lay == "vertical" {
				dir := "row"
				if lay == "vertical" {
					dir = "column"
				}
				css += "display:flex;flex-direction:" + dir + ";"
				if gap, ok := s.doc.EvalNum(n, "gap", t); ok {
					css += fmt.Sprintf("gap:%gpx;", gap)
				}
			}
			if n.Type == "ellipse" {
				css += "border-radius:50%;"
			}
			content := ""
			if n.Type == "text" || n.Type == "note" {
				if txt, ok := s.doc.EvalStr(n, "content", t); ok {
					fs, _ := s.doc.EvalNum(n, "fontSize", t)
					if fs <= 0 {
						fs = 16
					}
					css += fmt.Sprintf("font-size:%gpx;", fs)
					if r.W <= 0 {
						// Auto-width text has no box width; keep it on one line.
						css += "white-space:nowrap;"
					}
					if c, ok := evalColor(s.doc, n.Props["fill"], t); ok {
						css += "color:" + svgColor(c) + ";"
					}
					content = xmlEscape(txt)
				}
			}
			fmt.Fprintf(&b, `<div class="n" style="%s">%s`, css, content)
			emit(e.Children, r)
			b.WriteString("</div>")
		}
	}
	emit(roots, box)
	b.WriteString("</div>\n")
	return b.String()
}

func max64(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// cssVarValue renders a document Variable as a CSS custom-property
// value (IO-06 token sync).
func cssVarValue(v *pen.Variable) string {
	switch x := v.Value.(type) {
	case string:
		return x
	case float64:
		if v.Type == "number" {
			return fmt.Sprintf("%gpx", x)
		}
		return fmt.Sprintf("%g", x)
	case bool:
		return fmt.Sprintf("%v", x)
	}
	return ""
}

// ImportCSSVariables reads `--name: value` declarations (from a :root
// block or plain list) into document variables — requested code→design
// token sync (IO-06).
func (s *session) ImportCSSVariables(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	re := cssVarRe
	m := re.FindAllStringSubmatch(string(data), -1)
	if len(m) == 0 {
		return fmt.Errorf("no --custom properties in %s", path)
	}
	return s.ws.Edit("Import CSS variables", func(d *pen.Document) error {
		if d.Variables == nil {
			d.Variables = map[string]*pen.Variable{}
		}
		for _, mm := range m {
			name, val := mm[1], strings.TrimSpace(mm[2])
			switch {
			case strings.HasSuffix(val, "px"):
				f, _ := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 64)
				d.Variables[name] = &pen.Variable{Type: "number", Value: f}
			case val == "true" || val == "false":
				d.Variables[name] = &pen.Variable{Type: "boolean", Value: val == "true"}
			case strings.HasPrefix(val, "#") || strings.HasPrefix(val, "rgb"):
				if c := cssColor(val); c != "" {
					d.Variables[name] = &pen.Variable{Type: "color", Value: c}
				} else {
					d.Variables[name] = &pen.Variable{Type: "string", Value: val}
				}
			default:
				if f, err := strconv.ParseFloat(val, 64); err == nil {
					d.Variables[name] = &pen.Variable{Type: "number", Value: f}
				} else {
					d.Variables[name] = &pen.Variable{Type: "string", Value: val}
				}
			}
		}
		return nil
	})
}

var cssVarRe = regexp.MustCompile(`--([A-Za-z0-9_-]+)\s*:\s*([^;}]+)`)
