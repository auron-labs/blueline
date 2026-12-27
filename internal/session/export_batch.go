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
	"sync/atomic"
)

// ExportSelectionZip writes one file per selected layer, in selection order,
// into a ZIP. format is png, jpg, jpeg, webp or svg.
func (s *Session) ExportSelectionZip(path, format string, scale float64) error {
	layers, err := s.SelectedLayers()
	if err != nil {
		return err
	}
	scale = exportScale(scale)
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
			f.data = []byte(markup.SVG(s.markupSource(s.Layout().Boxes.At(e), []*ble.Expanded{e})))
			return f, nil
		}
		var err error
		f.img, err = s.renderLayer(&o, e, scale)
		return f, err
	}, func(_ int, f layerFile) error {
		if f.img != nil {
			var out bytes.Buffer
			if err := imageenc.Encode(&out, f.img, format); err != nil {
				return err
			}
			f.data = out.Bytes()
		}
		w, err := zw.Create(f.name)
		if err != nil {
			return fmt.Errorf("zip entry %s: %w", f.name, err)
		}
		if _, err := w.Write(f.data); err != nil {
			return fmt.Errorf("write %s: %w", f.name, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finish zip: %w", err)
	}
	return writeExport(path, buf.Bytes())
}

// ExportSelectionPDF writes one PDF page per selected layer, in selection
// order, to path. It fails when nothing exportable is selected.
func (s *Session) ExportSelectionPDF(path string, scale float64) error {
	layers, err := s.SelectedLayers()
	if err != nil {
		return err
	}
	return s.exportPDF(path, layers, scale)
}

// ExportSlidesPDF writes one PDF page per slide frame, in slide order, to
// path.
func (s *Session) ExportSlidesPDF(path string, scale float64) error {
	slides := s.Slides()
	if len(slides) == 0 {
		return errors.New("no slides to export")
	}
	return s.exportPDF(path, slides, scale)
}

func (s *Session) exportPDF(path string, layers []*ble.Expanded, scale float64) error {
	scale = exportScale(scale)
	// A page encodes while the next one renders, in the same window. Only
	// the rendering side reads the session.
	type rendered struct {
		img  *image.RGBA
		w, h float64
	}
	pages := make([]imageenc.Page, len(layers))
	var o offscreen
	err := pipeline(len(layers), func(i int) (rendered, error) {
		b := s.Layout().Boxes.At(layers[i])
		img, err := s.renderLayer(&o, layers[i], scale)
		return rendered{img, b.W, b.H}, err
	}, func(i int, r rendered) error {
		pages[i] = imageenc.NewPage(r.img, r.w, r.h)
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

// renderLayer draws e at scale with o (nil for a window of its own).
func (s *Session) renderLayer(o *offscreen, e *ble.Expanded, scale float64) (*image.RGBA, error) {
	b := s.Layout().Boxes.At(e)
	if int(b.W*scale) < 1 || int(b.H*scale) < 1 {
		return nil, fmt.Errorf("%s has no size to export", e.Name())
	}
	return s.paintRegion(o, b, scale, []*ble.Expanded{e}, false), nil
}

// LayerBytes renders the expanded layer e to format (png, jpg, webp or svg)
// at the given scale and returns the encoded bytes.
func (s *Session) LayerBytes(e *ble.Expanded, format string, scale float64) ([]byte, error) {
	if format == "svg" {
		return []byte(markup.SVG(s.markupSource(s.Layout().Boxes.At(e), []*ble.Expanded{e}))), nil
	}
	img, err := s.renderLayer(nil, e, scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := imageenc.Encode(&buf, img, format); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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

// pipeline calls render(i) for i from 0 to n-1 in turn, and encode(i, v)
// for each result in the same order on another goroutine, so that one page
// encodes while the next renders: rendering runs one at a time
// (RenderOffscreen) and leaves cores idle for much of it. At most one
// rendered result waits to be encoded. It stops at the first error.
func pipeline[T any](n int, render func(i int) (T, error), encode func(i int, v T) error) error {
	type job struct {
		i int
		v T
	}
	jobs := make(chan job)
	done := make(chan error, 1)
	var failed atomic.Bool
	go func() {
		var err error
		for j := range jobs {
			if err == nil {
				if err = encode(j.i, j.v); err != nil {
					failed.Store(true)
				}
			}
		}
		done <- err
	}()
	var err error
	for i := 0; i < n && !failed.Load(); i++ {
		var v T
		if v, err = render(i); err != nil {
			break
		}
		jobs <- job{i, v}
	}
	close(jobs)
	if encodeErr := <-done; err == nil {
		err = encodeErr
	}
	return err
}
