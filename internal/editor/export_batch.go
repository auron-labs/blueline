package editor

// export_batch.go: exports that produce one file or page per layer — a ZIP
// of the selected layers, a multi-page PDF of them, and a PDF of the slide
// frames (IO-04).

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"os"
	"strings"

	"penpoc/internal/pen"
)

// ExportSelectionZip writes one file per selected layer, in selection order,
// into a ZIP. format is png, jpg, jpeg, webp or svg.
func (s *session) ExportSelectionZip(path, format string, scale float64) error {
	layers, err := s.selectedLayers()
	if err != nil {
		return err
	}
	if scale <= 0 {
		scale = 2
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	taken := map[string]bool{}
	for _, e := range layers {
		data, err := s.layerBytes(e, format, scale)
		if err != nil {
			return err
		}
		w, err := zw.Create(uniqueFileName(layerName(e), "."+strings.TrimPrefix(format, "."), taken))
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// ExportSelectionPDF writes each selected layer on its own page, in selection
// order, each page sized to its layer.
func (s *session) ExportSelectionPDF(path string, scale float64) error {
	layers, err := s.selectedLayers()
	if err != nil {
		return err
	}
	return s.exportPDF(path, layers, scale)
}

// ExportSlidesPDF writes every slide frame as a PDF page in slide order, each
// page sized to its frame.
func (s *session) ExportSlidesPDF(path string, scale float64) error {
	s.refresh()
	slides := s.slides()
	if len(slides) == 0 {
		return fmt.Errorf("no slides to export")
	}
	return s.exportPDF(path, slides, scale)
}

func (s *session) exportPDF(path string, layers []*pen.Expanded, scale float64) error {
	if scale <= 0 {
		scale = 2
	}
	pages := make([]pdfPage, 0, len(layers))
	for _, e := range layers {
		b := s.boxes[e]
		img, err := s.renderLayer(e, scale)
		if err != nil {
			return err
		}
		pages = append(pages, pdfPage{img: img, w: b.W, h: b.H})
	}
	var buf bytes.Buffer
	if err := writePDF(&buf, pages); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// selectedLayers is the selection in selection order, or an error when
// nothing exportable is selected.
func (s *session) selectedLayers() ([]*pen.Expanded, error) {
	s.refresh()
	layers := s.selectionNodes()
	if len(layers) == 0 {
		return nil, fmt.Errorf("select the layers to export")
	}
	return layers, nil
}

// renderLayer paints one layer at scale.
func (s *session) renderLayer(e *pen.Expanded, scale float64) (*image.RGBA, error) {
	b := s.boxes[e]
	if int(b.W*scale) < 1 || int(b.H*scale) < 1 {
		return nil, fmt.Errorf("%s has no size to export", layerName(e))
	}
	return s.renderNode(e, b, scale), nil
}

// layerBytes encodes one layer as png, jpg, jpeg, webp or svg.
func (s *session) layerBytes(e *pen.Expanded, format string, scale float64) ([]byte, error) {
	if format == "svg" {
		return []byte(s.svgDocument(s.boxes[e], []*pen.Expanded{e})), nil
	}
	img, err := s.renderLayer(e, scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := encodeImage(&buf, img, format); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func layerName(e *pen.Expanded) string {
	if name := e.Node.Str("name"); name != "" {
		return name
	}
	return e.Node.ID
}

// safeFileName makes a layer name usable as a file name.
func safeFileName(name string) string {
	name = strings.TrimSpace(strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(name))
	if name == "" {
		return "layer"
	}
	return name
}

// uniqueFileName returns base+ext made safe for a ZIP entry and distinct from
// names already taken (case-insensitively), numbering repeats "name-2.ext".
func uniqueFileName(base, ext string, taken map[string]bool) string {
	base = safeFileName(base)
	name := base + ext
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s-%d%s", base, n, ext)
	}
	taken[strings.ToLower(name)] = true
	return name
}
