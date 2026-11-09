package editor

// pdf.go: minimal PDF writer for raster export. Each page is one image
// placed at the page's full size; the page size is the exported layer's
// size in design units (one unit per point) and the image carries the
// export scale, so higher scales raise resolution, not page size.

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"io"
	"math"
	"strconv"
	"strings"
)

type pdfPage struct {
	img  *image.RGBA
	w, h float64 // page size in points
}

// writePDF writes pages as a PDF document, one page each in order.
func writePDF(w io.Writer, pages []pdfPage) error {
	if len(pages) == 0 {
		return fmt.Errorf("no pages to export")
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
		imgID, err := writePDFImage(obj, p.img)
		if err != nil {
			return err
		}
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
	_, err := w.Write(out.Bytes())
	return err
}

// writePDFImage adds an RGB image object and returns its id. The image is
// flattened on white because the object carries no alpha.
func writePDFImage(obj func(string, []byte) int, img *image.RGBA) (int, error) {
	img = onWhite(img)
	b := img.Bounds()
	rgb := make([]byte, 0, b.Dx()*b.Dy()*3)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := img.Pix[(y-b.Min.Y)*img.Stride:]
		for x := 0; x < b.Dx(); x++ {
			rgb = append(rgb, row[x*4], row[x*4+1], row[x*4+2])
		}
	}
	z, err := deflate(rgb)
	if err != nil {
		return 0, err
	}
	return obj(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>",
		b.Dx(), b.Dy(), len(z)), z), nil
}

func deflate(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pdfNum formats a length with at most two decimals.
func pdfNum(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }
