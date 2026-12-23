package editor

// importer.go: image (PNG/JPEG/GIF/WebP/BMP) and editable-SVG import
// into real layers.

import (
	"blueline/internal/ble"
	"blueline/internal/imagestore"
	"blueline/internal/render"
	"blueline/internal/session"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/framework/errorreport"
)

func (s *canvas) ImportPath(p string) {
	var err error
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		err = s.ImportImageFile(p)
	case ".svg":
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
	name := pl.name
	if name == "" {
		name = filepath.Base(src)
	}
	w, h := float64(cfg.Width)/pl.scale, float64(cfg.Height)/pl.scale
	if pl.maxDim > 0 && (w > pl.maxDim || h > pl.maxDim) {
		f := pl.maxDim / math.Max(w, h)
		w, h = w*f, h*f
	}
	x, y := s.FreeSpot()
	var id string
	err = s.WS.Edit("Import image", func(d *ble.Document) error {
		id = d.NewID("image")
		n := ble.NewNode(id, "rectangle", map[string]any{
			"name": name, "x": x, "y": y, "width": w, "height": h,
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
	snippet, err := session.ParseHTMLSnippet(markup)
	switch {
	case errors.Is(err, session.ErrHTMLTooLarge):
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
			x1, y1 := atf(at, "x1"), atf(at, "y1")
			x2, y2 := atf(at, "x2"), atf(at, "y2")
			n := mkNode(newID, "path", at, ox+math.Min(x1, x2), oy+math.Min(y1, y2))
			n.Set("geometry", fmt.Sprintf("M%g %g L%g %g", x1-math.Min(x1, x2), y1-math.Min(y1, y2), x2-math.Min(x1, x2), y2-math.Min(y1, y2)))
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
	minX, minY, maxX, maxY := math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64, -math.MaxFloat64
	for _, ch := range rootN.Children() {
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
	for _, ch := range rootN.Children() {
		x, _ := ch.Num("x")
		y, _ := ch.Num("y")
		ch.Set("x", x-minX)
		ch.Set("y", y-minY)
	}
	err := s.WS.Edit("Import SVG", func(d *ble.Document) error {
		d.AddChild(s.DrawParent(), rootN)
		return nil
	})
	if err != nil {
		return err
	}
	_ = s.SelectByID([]string{rootN.ID})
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
