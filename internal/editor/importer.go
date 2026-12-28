package editor

// importer.go: image (PNG/JPEG/GIF/WebP/BMP) and editable-SVG import
// into real layers.

import (
	"blueline/internal/ble"
	"blueline/internal/domimport"
	"blueline/internal/imagestore"
	"blueline/internal/svgimport"
	"blueline/internal/textfmt"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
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
		f := pl.maxDim / max(w, h)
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
	inBackground(s.runOnMain, "canvas.pasteHTML", func() func() {
		snippet.LoadHTMLImages()
		return insert
	})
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
	res, err := svgimport.Import([]byte(markup), name, s.Doc.IDAllocator())
	if err != nil {
		return err
	}
	x, y := s.FreeSpot()
	res.Root.Set("x", x)
	res.Root.Set("y", y)
	err = s.WS.Edit("Import SVG", func(d *ble.Document) error {
		d.AddChild(s.DrawParent(), res.Root)
		return nil
	})
	if err != nil {
		return err
	}
	s.showError(s.SelectByID([]string{res.Root.ID}))
	if len(res.Unsupported) > 0 {
		s.Status = "Imported without " + textfmt.List(res.Unsupported)
	}
	return nil
}
