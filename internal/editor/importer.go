package editor

// importer.go: image (PNG/JPEG/GIF/WebP/BMP) and editable-SVG import
// into real layers.

import (
	"blueline/internal/ble"
	"blueline/internal/domimport"
	"blueline/internal/imagestore"
	"blueline/internal/render"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/framework/errorreport"
)

func (s *canvas) ImportPath(p string) {
	var err error
	switch {
	case imagestore.IsImageFile(p):
		err = s.ImportImageFile(p)
	case strings.EqualFold(filepath.Ext(p), ".svg"):
		err = s.ImportSVGFile(p)
	default:
		s.Status = "Unsupported file: " + filepath.Base(p)
		return
	}
	if err != nil {
		s.Status = err.Error()
	}
}

// ImportImageFile stores a bitmap with the document and inserts an
// image-fill node for it.
func (s *canvas) ImportImageFile(src string) error {
	return s.importImage(src, imagePlacement{scale: 1, maxDim: 800})
}

// imagePlacement says how an imported bitmap becomes a node: the node is the
// bitmap's pixel size divided by scale, shrunk to fit maxDim when that is
// set, and put in free space beside the content. The layer is selected when
// selectNew is set. The layer is called name, or the file's name when that is
// empty.
type imagePlacement struct {
	scale  float64
	maxDim float64
	name   string

	selectNew bool
}

func (s *canvas) importImage(src string, pl imagePlacement) error {
	url, cfg, err := imagestore.StoreFile(s.Doc.Dir(), src)
	if err != nil {
		return err
	}
	if pl.name == "" {
		pl.name = filepath.Base(src)
	}
	return s.placeImage(url, cfg, pl)
}

// placeImage adds a layer showing the stored image at url, of size cfg.
func (s *canvas) placeImage(url string, cfg image.Config, pl imagePlacement) error {
	w, h := float64(cfg.Width)/pl.scale, float64(cfg.Height)/pl.scale
	if pl.maxDim > 0 && (w > pl.maxDim || h > pl.maxDim) {
		f := pl.maxDim / math.Max(w, h)
		w, h = w*f, h*f
	}
	x, y := s.FreeSpot()
	var id string
	err := s.WS.Edit("Import image", func(d *ble.Document) error {
		id = d.NewID("image")
		n := ble.NewNode(id, "rectangle", map[string]any{
			"name": pl.name, "x": x, "y": y, "width": w, "height": h,
			"fill": []any{map[string]any{"type": "image", "url": url, "mode": "cover"}},
		})
		d.AddChild(s.DrawParent(), n)
		return nil
	})
	if err == nil && pl.selectNew {
		err = s.SelectByID([]string{id})
	}
	return err
}

// pasteHTML inserts an HTML snippet as layers. Images on the network are
// fetched off the UI thread first.
func (s *canvas) pasteHTML(markup string) {
	snippet, err := domimport.ParseHTML(markup)
	switch {
	case errors.Is(err, domimport.ErrHTMLTooLarge):
		s.Status = err.Error()
		return
	case err != nil:
		s.Status = "Nothing to paste"
		return
	}
	insert := func() {
		x, y := s.FreeSpot()
		if _, err := s.ImportDOMCapture(snippet, x, y); err != nil {
			s.Status = err.Error()
		}
	}
	if !snippet.NeedsFetch() {
		snippet.LoadHTMLImages()
		insert()
		return
	}
	s.Status = "Pasting…"
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("canvas.pasteHTML", "editor")
		snippet.LoadHTMLImages()
		s.runOnMain(insert)
	}()
}

type svgXML struct {
	XMLName  xml.Name
	Text     string     `xml:",chardata"`
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []svgXML   `xml:",any"`
}

// ImportSVGFile parses an SVG file into editable layers.
func (s *canvas) ImportSVGFile(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // G304: reads the svg path the import named
	if err != nil {
		return fmt.Errorf("read svg file: %w", err)
	}
	return s.ImportSVGString(string(data), filepath.Base(path))
}

// ImportSVGString parses SVG markup (e.g. copied from Figma) into
// editable layers.
func (s *canvas) ImportSVGString(markup, name string) error {
	var root svgXML
	if err := xml.Unmarshal([]byte(markup), &root); err != nil { //nolint:musttag // svgXML.XMLName stays untagged so each element records its own name
		return fmt.Errorf("svg import: %w", err)
	}
	ox, oy := s.FreeSpot()
	newID := s.Doc.IDAllocator()
	var conv func(x *svgXML, parent *ble.Node)
	conv = func(x *svgXML, parent *ble.Node) {
		at := attrMap(x)
		switch x.XMLName.Local {
		case "svg", "g":
			for i := range x.Children {
				conv(&x.Children[i], parent)
			}
		case "rect":
			n := mkNode(newID, "rectangle", at, ox+atf(at, "x"), oy+atf(at, "y"))
			parent.AppendChild(n)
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
			parent.AppendChild(n)
		case "line":
			from, to := ble.Point{X: atf(at, "x1"), Y: atf(at, "y1")}, ble.Point{X: atf(at, "x2"), Y: atf(at, "y2")}
			o := ble.BoundsOf(from, to)
			n := mkNode(newID, "path", at, ox+o.X, oy+o.Y)
			n.Set("geometry", render.SVGPathData(func(b render.PathBuilder) {
				b.MoveTo(from.X-o.X, from.Y-o.Y)
				b.LineTo(to.X-o.X, to.Y-o.Y)
			}))
			parent.AppendChild(n)
		case "path":
			gd := at["d"]
			if gd == "" {
				return
			}
			g, err := render.ParseSVGPath(gd)
			if err != nil {
				return
			}
			n := mkNode(newID, "path", at, ox+float64(g.Bounds.X), oy+float64(g.Bounds.Y))
			n.Set("width", float64(max(g.Bounds.W, 1)))
			n.Set("height", float64(max(g.Bounds.H, 1)))
			n.Set("geometry", gd)
			parent.AppendChild(n)
		case "text":
			n := mkNode(newID, "text", at, ox+atf(at, "x"), oy+atf(at, "y"))
			n.Set("content", strings.TrimSpace(innerText(*x)))
			n.Set("width", "fit_content")
			n.Set("height", "fit_content")
			parent.AppendChild(n)
		}
	}
	rootN := ble.NewNode(newID("svg"), "group", map[string]any{
		"name": name,
	})
	conv(&root, rootN)
	if len(rootN.Children()) == 0 {
		return fmt.Errorf("svg import: no drawable elements in %s", name)
	}
	var boxes []ble.Rect
	for _, ch := range rootN.Children() {
		x, _ := ch.Num("x")
		y, _ := ch.Num("y")
		w, _ := ch.Num("width")
		h, _ := ch.Num("height")
		boxes = append(boxes, ble.Rect{X: x, Y: y, W: w, H: h})
	}
	all, _ := ble.UnionAll(boxes...)
	rootN.Set("x", all.X)
	rootN.Set("y", all.Y)
	rootN.Set("width", all.W)
	rootN.Set("height", all.H)
	for i, ch := range rootN.Children() {
		ch.Set("x", boxes[i].X-all.X)
		ch.Set("y", boxes[i].Y-all.Y)
	}
	err := s.WS.Edit("Import SVG", func(d *ble.Document) error {
		d.AddChild(s.DrawParent(), rootN)
		return nil
	})
	if err != nil {
		return err
	}
	s.showError(s.SelectByID([]string{rootN.ID}))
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

func mkNode(newID func(string) string, typ string, at map[string]string, x, y float64) *ble.Node {
	n := ble.NewNode(newID(typ), typ, map[string]any{"x": x, "y": y})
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
