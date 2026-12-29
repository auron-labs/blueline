package session

// export_batch.go: exports that produce one file or page per layer — a ZIP
// of the selected layers, a multi-page PDF of them, and a PDF of the slide
// frames.

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/markup"
	"blueline/internal/session/imageenc"
	"bytes"
	"errors"
	"fmt"
	"image"
	"regexp"
	"strings"
)

// ExportSelectionZip writes one file per selected layer, in selection order,
// into a ZIP. format is png, jpg, jpeg, webp or svg. For svg it returns what
// the files do not hold as the canvas shows it (markup.SVG).
func (s *Session) ExportSelectionZip(path, format string, scale float64) (unsupported []string, err error) {
	s = s.forExport()
	layers, err := s.SelectedLayers()
	if err != nil {
		return nil, err
	}
	scale = exportScale(scale)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	taken := map[string]bool{}
	files := make([]struct {
		name string
		data []byte
	}, len(layers))
	for i, e := range layers {
		files[i].name = UniqueFileName(e.Name(), "."+strings.TrimPrefix(format, "."), taken)
	}
	if format == "svg" {
		sources := make([]markup.Source, len(layers))
		for i, e := range layers {
			sources[i] = s.layerSource(e)
		}
		var docs []string
		docs, unsupported = markup.SVGs(sources)
		for i, doc := range docs {
			files[i].data = []byte(doc)
		}
	} else {
		err = renderEach(len(layers), func(o *offscreen, i int) (bool, error) {
			return true, s.paintLayer(o, layers[i], scale)
		}, func(i int, img *image.RGBA) error {
			var out bytes.Buffer
			err := imageenc.Encode(&out, img, format)
			files[i].data = out.Bytes()
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return nil, fmt.Errorf("zip entry %s: %w", f.name, err)
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, fmt.Errorf("write %s: %w", f.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("finish zip: %w", err)
	}
	return unsupported, writeExport(path, buf.Bytes())
}

// ExportSelectionPDF writes one PDF page per selected layer, in selection
// order, to path. It fails when nothing exportable is selected.
func (s *Session) ExportSelectionPDF(path string, scale float64) error {
	s = s.forExport()
	layers, err := s.SelectedLayers()
	if err != nil {
		return err
	}
	return s.exportPDF(path, layers, scale)
}

// ExportSlidesPDF writes one PDF page per slide frame, in slide order, to
// path.
func (s *Session) ExportSlidesPDF(path string, scale float64) error {
	s = s.forExport()
	slides := s.Slides()
	if len(slides) == 0 {
		return errors.New("no slides to export")
	}
	return s.exportPDF(path, slides, scale)
}

func (s *Session) exportPDF(path string, layers []*ble.Expanded, scale float64) error {
	scale = exportScale(scale)
	pages := make([]imageenc.Page, len(layers))
	boxes := s.Layout().Boxes
	err := renderEach(len(layers), func(o *offscreen, i int) (bool, error) {
		return true, s.paintLayer(o, layers[i], scale)
	}, func(i int, img *image.RGBA) error {
		b := boxes.At(layers[i])
		pages[i] = imageenc.NewPage(img, b.W, b.H)
		return nil
	})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := imageenc.PDF(&buf, pages); err != nil {
		return err
	}
	return writeExport(path, buf.Bytes())
}

// SelectedLayers is the selection in selection order, or an error when
// nothing exportable is selected.
func (s *Session) SelectedLayers() ([]*ble.Expanded, error) {
	layers := s.SelectionNodes()
	if len(layers) == 0 {
		return nil, errors.New("select the layers to export")
	}
	return layers, nil
}

// layerSource is e alone, placed where it is in the design.
func (s *Session) layerSource(e *ble.Expanded) markup.Source {
	return s.markupSource(s.shadowedBox(e, s.Layout().Boxes.At(e)), []*ble.Expanded{e})
}

// paintLayer draws e at scale with o.
func (s *Session) paintLayer(o *offscreen, e *ble.Expanded, scale float64) error {
	b := s.Layout().Boxes.At(e)
	if int(b.W*scale) < 1 || int(b.H*scale) < 1 {
		return fmt.Errorf("%s has no size to export", e.Name())
	}
	s.paintNode(o, e, b, scale)
	return nil
}

// LayerBytes renders the expanded layer e to format (png, jpg, webp or svg)
// at the given scale and returns the encoded bytes, with, for svg, what they
// do not hold as the canvas shows it (markup.SVG).
func (s *Session) LayerBytes(e *ble.Expanded, format string, scale float64) (data []byte, unsupported []string, err error) {
	if format == "svg" {
		svg, unsupported := markup.SVG(s.layerSource(e))
		return []byte(svg), unsupported, nil
	}
	var o offscreen
	if err := s.paintLayer(&o, e, scale); err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	if err := imageenc.Encode(&buf, o.image(), format); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), nil, nil
}

// LayerPNGs is LayerBytes as PNG for each of layers, several rendered at once.
// A layer with no size to draw is nil.
func (s *Session) LayerPNGs(layers []*ble.Expanded, scale float64) ([][]byte, error) {
	out := make([][]byte, len(layers))
	err := renderEach(len(layers), func(o *offscreen, i int) (bool, error) {
		b := s.Layout().Boxes.At(layers[i])
		if int(b.W*scale) < 1 || int(b.H*scale) < 1 {
			return false, nil
		}
		s.paintNode(o, layers[i], b, scale)
		return true, nil
	}, func(i int, img *image.RGBA) error {
		var buf bytes.Buffer
		err := imageenc.PNG(&buf, img)
		out[i] = buf.Bytes()
		return err
	})
	return out, err
}

// SafeFileName makes name usable as a file name on every system: characters
// Windows or a ZIP reader would take as a path or refuse become "-", trailing
// dots and spaces go, a name Windows reserves for a device gets a "_" in
// front, and "layer" stands in for nothing.
func SafeFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return "layer"
	}
	stem, _, _ := strings.Cut(name, ".")
	if windowsDeviceName.MatchString(stem) {
		name = "_" + name
	}
	return name
}

var windowsDeviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

// UniqueFileName returns base+ext made safe for a ZIP entry and distinct from
// names already taken (case-insensitively), numbering repeats "name-2.ext".
func UniqueFileName(base, ext string, taken map[string]bool) string {
	base = SafeFileName(base)
	name := base + ext
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = docpath.Numbered(base, "-", n) + ext
	}
	taken[strings.ToLower(name)] = true
	return name
}
