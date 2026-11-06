package editor

// importer.go: image (PNG/JPEG/GIF/WebP/BMP) and editable-SVG import
// into real layers (IO-01).

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"penpoc/internal/pen"
)

// importPath routes a dropped/copied file path to the right importer.
func (s *session) importPath(p string) {
	var err error
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		err = s.ImportImageFile(p)
	case ".svg":
		err = s.ImportSVGFile(p)
	default:
		s.status = "Unsupported file: " + filepath.Base(p)
		return
	}
	if err != nil {
		s.status = err.Error()
	}
}

// ImportImageFile copies a bitmap next to the document and inserts an
// image-fill node at the canvas center.
func (s *session) ImportImageFile(src string) error {
	name, cfg, err := s.copyImageBeside(src)
	if err != nil {
		return err
	}
	w, h := float64(cfg.Width), float64(cfg.Height)
	if maxDim := 800.0; w > maxDim || h > maxDim {
		f := maxDim / math.Max(w, h)
		w, h = w*f, h*f
	}
	err = s.ws.Edit("Import image", func(d *pen.Document) error {
		n := &pen.Node{Type: "rectangle", ID: d.NewID("image"), Props: map[string]any{
			"name": name, "x": 60.0, "y": 60.0, "width": w, "height": h,
			"fill": []any{map[string]any{"type": "image", "url": name, "mode": "cover"}},
		}}
		d.AddChild(s.drawParent(), n)
		return nil
	})
	if err != nil {
		return err
	}
	s.refresh()
	return nil
}

// copyImageBeside copies a bitmap into the document's folder and returns the
// URL to reference it by and its size.
func (s *session) copyImageBeside(src string) (string, image.Config, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", image.Config{}, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", image.Config{}, fmt.Errorf("image import: %w", err)
	}
	dst := filepath.Join(s.doc.Dir(), filepath.Base(src))
	if src != dst {
		if err := os.WriteFile(dst, data, 0644); err != nil {
			return "", image.Config{}, err
		}
	}
	return filepath.Base(src), cfg, nil
}

// ---------- editable SVG import ----------

type svgXML struct {
	XMLName  xml.Name
	Text     string     `xml:",chardata"`
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []svgXML   `xml:",any"`
}

// ImportSVGFile parses an SVG file into editable layers (IO-01).
func (s *session) ImportSVGFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return s.ImportSVGString(string(data), filepath.Base(path))
}

// ImportSVGString parses SVG markup (e.g. copied from Figma) into
// editable layers.
func (s *session) ImportSVGString(markup, name string) error {
	var root svgXML
	if err := xml.Unmarshal([]byte(markup), &root); err != nil {
		return fmt.Errorf("svg import: %w", err)
	}
	ox, oy := 60.0, 60.0
	var nodes []*pen.Node
	newID := s.doc.IDAllocator()
	var conv func(x *svgXML, parent *pen.Node)
	conv = func(x *svgXML, parent *pen.Node) {
		at := attrMap(x)
		switch x.XMLName.Local {
		case "svg", "g":
			for i := range x.Children {
				conv(&x.Children[i], parent)
			}
		case "rect":
			n := mkNode(newID, "rectangle", at, ox, oy)
			nodes = append(nodes, n)
			parent.Children = append(parent.Children, n)
		case "circle", "ellipse":
			n := mkNode(newID, "ellipse", at, ox, oy)
			if x.XMLName.Local == "circle" {
				r := atf(at, "r")
				n.Set("x", ox+atf(at, "cx")-r)
				n.Set("y", oy+atf(at, "cy")-r)
				n.Set("width", 2*r)
				n.Set("height", 2*r)
			} else {
				n.Set("x", ox+atf(at, "cx")-atf(at, "rx"))
				n.Set("y", oy+atf(at, "cy")-atf(at, "ry"))
				n.Set("width", 2*atf(at, "rx"))
				n.Set("height", 2*atf(at, "ry"))
			}
			nodes = append(nodes, n)
			parent.Children = append(parent.Children, n)
		case "line":
			x1, y1 := atf(at, "x1"), atf(at, "y1")
			x2, y2 := atf(at, "x2"), atf(at, "y2")
			n := mkNode(newID, "path", at, ox+math.Min(x1, x2), oy+math.Min(y1, y2))
			n.Set("geometry", fmt.Sprintf("M%g %g L%g %g", x1-math.Min(x1, x2), y1-math.Min(y1, y2), x2-math.Min(x1, x2), y2-math.Min(y1, y2)))
			nodes = append(nodes, n)
			parent.Children = append(parent.Children, n)
		case "path":
			gd := at["d"]
			if gd == "" {
				return
			}
			g, err := parseSVGPath(gd)
			if err != nil {
				return
			}
			n := mkNode(newID, "path", at, ox+float64(g.bounds.x), oy+float64(g.bounds.y))
			n.Set("width", float64(max32(g.bounds.w, 1)))
			n.Set("height", float64(max32(g.bounds.h, 1)))
			n.Set("geometry", gd)
			nodes = append(nodes, n)
			parent.Children = append(parent.Children, n)
		case "text":
			n := mkNode(newID, "text", at, ox, oy)
			n.Set("content", strings.TrimSpace(innerText(*x)))
			n.Set("width", "fit")
			n.Set("height", "fit")
			nodes = append(nodes, n)
			parent.Children = append(parent.Children, n)
		}
	}
	rootN := &pen.Node{Type: "group", ID: newID("svg"), Props: map[string]any{
		"name": name,
	}}
	conv(&root, rootN)
	if len(rootN.Children) == 0 {
		return fmt.Errorf("svg import: no drawable elements in %s", name)
	}
	// Size the wrapper group to its children's bounding box.
	minX, minY, maxX, maxY := math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64, -math.MaxFloat64
	for _, ch := range rootN.Children {
		x, _ := ch.Num("x")
		y, _ := ch.Num("y")
		w, _ := ch.Num("width")
		h, _ := ch.Num("height")
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x+w), math.Max(maxY, y+h)
	}
	rootN.Set("x", minX)
	rootN.Set("y", minY)
	rootN.Set("width", maxX-minX)
	rootN.Set("height", maxY-minY)
	for _, ch := range rootN.Children {
		x, _ := ch.Num("x")
		y, _ := ch.Num("y")
		ch.Set("x", x-minX)
		ch.Set("y", y-minY)
	}
	err := s.ws.Edit("Import SVG", func(d *pen.Document) error {
		d.AddChild(s.drawParent(), rootN)
		return nil
	})
	if err != nil {
		return err
	}
	s.refresh()
	for _, n := range nodes {
		if e := s.findPath(n.ID); e != nil {
			s.sel = []string{s.pathOf(e)}
			break
		}
	}
	return nil
}

func innerText(x svgXML) string {
	var b strings.Builder
	b.WriteString(x.Text)
	for _, ch := range x.Children {
		b.WriteString(innerText(ch))
	}
	return b.String()
}

func attrMap(x *svgXML) map[string]string {
	m := map[string]string{}
	for _, a := range x.Attrs {
		m[a.Name.Local] = a.Value
	}
	return m
}

func atf(at map[string]string, k string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSuffix(at[k], "px"), 64)
	return f
}

// mkNode builds a node honoring basic SVG attrs.
func mkNode(newID func(string) string, typ string, at map[string]string, x, y float64) *pen.Node {
	n := &pen.Node{Type: typ, ID: newID(typ), Props: map[string]any{"x": x, "y": y}}
	if w := atf(at, "width"); w > 0 {
		n.Set("width", w)
	}
	if h := atf(at, "height"); h > 0 {
		n.Set("height", h)
	}
	if f := at["fill"]; f != "" && f != "none" {
		n.Set("fill", f)
	}
	if st := at["stroke"]; st != "" && st != "none" {
		n.Set("stroke", st)
		if sw := atf(at, "stroke-width"); sw > 0 {
			n.Set("strokeWidth", sw)
		}
	}
	if fs := atf(at, "font-size"); fs > 0 {
		n.Set("fontSize", fs)
	}
	return n
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
