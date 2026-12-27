package imageenc

// pdf.go: minimal PDF writer for raster export. Each page is one image
// placed at the page's full size; the page size is the exported layer's
// size in design units (one unit per point) and the image carries the
// export scale, so higher scales raise resolution, not page size.

import (
	"blueline/internal/ble"
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
)

// Page is a page of a PDF: its picture, flattened on white and deflated
// (NewPage), and its size.
type Page struct {
	w, h   float64 // page size in points
	pw, ph int     // picture size in pixels
	data   []byte  // the picture's RGB rows, as a zlib stream
}

// NewPage is a page w by h points showing img.
func NewPage(img *image.RGBA, w, h float64) Page {
	enc := newPDFEncoder(img.Bounds().Dx(), img.Bounds().Dy(), w, h, 1)
	_ = enc.Add(0, img) // cannot fail
	return enc.page()
}

// pdfEncoder makes a page's picture. It is flattened on white because the
// image object carries no alpha; its rows are flattened and deflated on every
// core (zlibStrips).
type pdfEncoder struct {
	size  Page // without its picture
	bands []zlibBand
}

// NewPDFEncoder is the encoder of a page w by h points showing a picture pw by
// ph pixels, handed over in bands.
func NewPDFEncoder(pw, ph int, w, h float64, bands int) BandEncoder {
	return newPDFEncoder(pw, ph, w, h, bands)
}

func newPDFEncoder(pw, ph int, w, h float64, bands int) *pdfEncoder {
	return &pdfEncoder{size: Page{w: w, h: h, pw: pw, ph: ph}, bands: make([]zlibBand, bands)}
}

func (e *pdfEncoder) Unit() int { return 1 }

func (e *pdfEncoder) Add(i int, img *image.RGBA) error {
	b := img.Bounds()
	e.bands[i] = zlibStrips(b.Dy(), 3*b.Dx(), func(y0, y1 int, buf []byte) []byte {
		for y := y0; y < y1; y++ {
			buf = whiteRGB(img, b.Min.Y+y, buf)
		}
		return buf
	})
	return nil
}

func (e *pdfEncoder) page() Page {
	page := e.size
	page.data = bytes.Join(zlibJoin(e.bands), nil)
	return page
}

// Finish writes the picture as a PDF of one page.
func (e *pdfEncoder) Finish(w io.Writer) error { return PDF(w, []Page{e.page()}) }

// PDF writes a PDF 1.4 file of pages, one picture each.
func PDF(w io.Writer, pages []Page) error {
	if len(pages) == 0 {
		return errors.New("no pages to export")
	}
	var out bytes.Buffer
	var offsets []int // offsets[i] is the byte offset of object i+1
	obj := func(body string, stream []byte) (id int) {
		offsets = append(offsets, out.Len())
		id = len(offsets)
		fmt.Fprintf(&out, "%d 0 obj\n%s\n", id, body)
		if stream != nil {
			out.WriteString("stream\n")
			out.Write(stream)
			out.WriteString("\nendstream\n")
		}
		out.WriteString("endobj\n")
		return id
	}

	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	// Objects 1 and 2 are reserved for the catalog and page tree, which are
	// written last because the tree lists every page.
	offsets = append(offsets, 0, 0)
	kids := make([]string, 0, len(pages))
	for _, p := range pages {
		imgID := obj(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>",
			p.pw, p.ph, len(p.data)), p.data)
		content := fmt.Sprintf("q %s 0 0 %s 0 0 cm /Im0 Do Q", pdfNum(p.w), pdfNum(p.h))
		contentID := obj(fmt.Sprintf("<< /Length %d >>", len(content)), []byte(content))
		pageID := obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Contents %d 0 R /Resources << /XObject << /Im0 %d 0 R >> >> >>",
			pdfNum(p.w), pdfNum(p.h), contentID, imgID), nil)
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
	}
	setObj := func(id int, body string) {
		offsets[id-1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	setObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	setObj(2, fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), strings.Join(kids, " ")))

	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	if _, err := w.Write(out.Bytes()); err != nil {
		return fmt.Errorf("write pdf: %w", err)
	}
	return nil
}

// pdfNum formats a length with at most two decimals.
func pdfNum(v float64) string { return strconv.FormatFloat(ble.RoundTo(v, 2), 'f', -1, 64) }
