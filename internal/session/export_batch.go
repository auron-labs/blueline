package session

// export_batch.go: exports that produce one file or page per layer — a ZIP
// of the selected layers, a multi-page PDF of them, and a PDF of the slide
// frames.

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/markup"
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
)

// ExportSelectionZip writes one file per selected layer, in selection order,
// into a ZIP. format is png, jpg, jpeg, webp or svg.
func (s *Session) ExportSelectionZip(path, format string, scale float64) error {
	layers, err := s.SelectedLayers()
	if err != nil {
		return err
	}
	if scale <= 0 {
		scale = 2
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	taken := map[string]bool{}
	// A picture encodes while the next layer renders, in the same window.
	// Only the rendering side reads the session.
	type layerFile struct {
		name string
		img  *image.RGBA // nil for SVG
		data []byte
	}
	var o offscreen
	err = pipeline(len(layers), func(i int) (layerFile, error) {
		e := layers[i]
		f := layerFile{name: UniqueFileName(e.Name(), "."+strings.TrimPrefix(format, "."), taken)}
		if format == "svg" {
			f.data = []byte(markup.SVG(s.markupSource(s.Layout().Boxes[e], []*ble.Expanded{e})))
			return f, nil
		}
		var err error
		f.img, err = s.renderLayer(&o, e, scale)
		return f, err
	}, func(_ int, f layerFile) error {
		if f.img != nil {
			var out bytes.Buffer
			if err := encodeImage(&out, f.img, format); err != nil {
				return err
			}
			f.data = out.Bytes()
		}
		w, err := zw.Create(f.name)
		if err != nil {
			return err
		}
		_, err = w.Write(f.data)
		return err
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func (s *Session) ExportSelectionPDF(path string, scale float64) error {
	layers, err := s.SelectedLayers()
	if err != nil {
		return err
	}
	return s.exportPDF(path, layers, scale)
}

func (s *Session) ExportSlidesPDF(path string, scale float64) error {
	slides := s.Slides()
	if len(slides) == 0 {
		return errors.New("no slides to export")
	}
	return s.exportPDF(path, slides, scale)
}

func (s *Session) exportPDF(path string, layers []*ble.Expanded, scale float64) error {
	if scale <= 0 {
		scale = 2
	}
	// A page encodes while the next one renders, in the same window. Only
	// the rendering side reads the session.
	type rendered struct {
		img  *image.RGBA
		w, h float64
	}
	pages := make([]pdfPage, len(layers))
	var o offscreen
	err := pipeline(len(layers), func(i int) (rendered, error) {
		b := s.Layout().Boxes[layers[i]]
		img, err := s.renderLayer(&o, layers[i], scale)
		return rendered{img, b.W, b.H}, err
	}, func(i int, r rendered) error {
		pages[i] = newPDFPage(r.img, r.w, r.h)
		return nil
	})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := writePDF(&buf, pages); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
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

// renderLayer draws e at scale with o (nil for a window of its own).
func (s *Session) renderLayer(o *offscreen, e *ble.Expanded, scale float64) (*image.RGBA, error) {
	b := s.Layout().Boxes[e]
	if int(b.W*scale) < 1 || int(b.H*scale) < 1 {
		return nil, fmt.Errorf("%s has no size to export", e.Name())
	}
	return s.renderNode(o, e, b, scale), nil
}

func (s *Session) LayerBytes(e *ble.Expanded, format string, scale float64) ([]byte, error) {
	if format == "svg" {
		return []byte(markup.SVG(s.markupSource(s.Layout().Boxes[e], []*ble.Expanded{e}))), nil
	}
	img, err := s.renderLayer(nil, e, scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := encodeImage(&buf, img, format); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func SafeFileName(name string) string {
	name = strings.TrimSpace(strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(name))
	if name == "" {
		return "layer"
	}
	return name
}

// UniqueFileName returns base+ext made safe for a ZIP entry and distinct from
// names already taken (case-insensitively), numbering repeats "name-2.ext".
func UniqueFileName(base, ext string, taken map[string]bool) string {
	base = SafeFileName(base)
	name := base + ext
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s-%d%s", base, n, ext)
	}
	taken[strings.ToLower(name)] = true
	return name
}
