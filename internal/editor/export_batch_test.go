package editor

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/webp"

	"penpoc/internal/pen"
)

// batchSession has two frames named alike plus a loose rectangle, so name
// de-duplication and slide filtering both have something to do.
func batchSession(t *testing.T) (*session, string) {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	dir := t.TempDir()
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[
		{"type":"frame","id":"a","name":"Card","x":0,"y":0,"width":200,"height":120,"fill":"#3366FF"},
		{"type":"frame","id":"b","name":"card","x":300,"y":0,"width":80,"height":60,"fill":"#FF0000"},
		{"type":"rectangle","id":"c","name":"Card","x":0,"y":300,"width":50,"height":50,"fill":"#00FF00"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s, dir
}

type pdfInfo struct {
	pages  [][2]float64 // MediaBox width, height per page
	images [][]byte     // decoded RGB of each page image
}

// readPDF checks the xref offsets and returns the page sizes and images.
func readPDF(t *testing.T, data []byte) pdfInfo {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.4")) || !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatal("not a PDF")
	}
	start, err := strconv.Atoi(string(regexp.MustCompile(`startxref\n(\d+)`).FindSubmatch(data)[1]))
	if err != nil || !bytes.HasPrefix(data[start:], []byte("xref\n0 ")) {
		t.Fatalf("startxref %d does not point at the xref table", start)
	}
	rows := regexp.MustCompile(`(?m)^(\d{10}) 00000 n $`).FindAllSubmatch(data[start:], -1)
	for i, r := range rows {
		off, _ := strconv.Atoi(string(r[1]))
		if !bytes.HasPrefix(data[off:], []byte(strconv.Itoa(i+1)+" 0 obj")) {
			t.Fatalf("xref entry %d points at %q", i+1, data[off:off+12])
		}
	}
	var info pdfInfo
	for _, m := range regexp.MustCompile(`/Type /Page /Parent[^\n]*?/MediaBox \[0 0 ([\d.]+) ([\d.]+)\]`).FindAllSubmatch(data, -1) {
		w, _ := strconv.ParseFloat(string(m[1]), 64)
		h, _ := strconv.ParseFloat(string(m[2]), 64)
		info.pages = append(info.pages, [2]float64{w, h})
	}
	count := regexp.MustCompile(`/Type /Pages /Count (\d+)`).FindSubmatch(data)
	if count == nil || string(count[1]) != strconv.Itoa(len(info.pages)) {
		t.Fatalf("page tree count %q, found %d pages", count, len(info.pages))
	}
	for _, m := range regexp.MustCompile(`(?s)/Subtype /Image /Width (\d+) /Height (\d+) /ColorSpace /DeviceRGB[^\n]*?/Length (\d+) >>\nstream\n`).FindAllSubmatchIndex(data, -1) {
		n, _ := strconv.Atoi(string(data[m[6]:m[7]]))
		zr, err := zlib.NewReader(bytes.NewReader(data[m[1] : m[1]+n]))
		if err != nil {
			t.Fatal(err)
		}
		rgb, err := io.ReadAll(zr)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := strconv.Atoi(string(data[m[2]:m[3]]))
		h, _ := strconv.Atoi(string(data[m[4]:m[5]]))
		if len(rgb) != w*h*3 {
			t.Fatalf("image %dx%d holds %d bytes", w, h, len(rgb))
		}
		info.images = append(info.images, rgb)
	}
	return info
}

func TestExportWEBPDecodesToTheRenderedSelection(t *testing.T) {
	s, dir := batchSession(t)
	s.sel = []string{"a"}
	out := filepath.Join(dir, "card.webp")
	if err := s.ExportImage(out, 2); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := webp.Decode(f)
	if err != nil {
		t.Fatalf("not a WEBP: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 400 || b.Dy() != 240 {
		t.Fatalf("WEBP is %dx%d, want 400x240", b.Dx(), b.Dy())
	}
	if r, g, b, _ := img.At(200, 120).RGBA(); r>>8 != 0x33 || g>>8 != 0x66 || b>>8 != 0xFF {
		t.Fatalf("centre pixel %02x%02x%02x, want 3366ff", r>>8, g>>8, b>>8)
	}
}

func TestExportSelectionZipNamesLayersUniquely(t *testing.T) {
	s, dir := batchSession(t)
	s.sel = []string{"b", "a", "c"}
	out := filepath.Join(dir, "layers.zip")
	if err := s.ExportSelectionZip(out, "webp", 1); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		img, err := webp.Decode(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		want := map[string][2]int{"card.webp": {80, 60}, "Card-2.webp": {200, 120}, "Card-3.webp": {50, 50}}[f.Name]
		if b := img.Bounds(); b.Dx() != want[0] || b.Dy() != want[1] {
			t.Errorf("%s is %dx%d, want %dx%d", f.Name, b.Dx(), b.Dy(), want[0], want[1])
		}
	}
	if got := strings.Join(names, ","); got != "card.webp,Card-2.webp,Card-3.webp" {
		t.Fatalf("entries %s, want selection order with numbered repeats", got)
	}
}

func TestExportSelectionZipSVGAndPNG(t *testing.T) {
	s, dir := batchSession(t)
	s.sel = []string{"a", "b"}
	for format, check := range map[string]func([]byte) bool{
		"svg": func(b []byte) bool { return bytes.Contains(b, []byte("<svg")) && !bytes.Contains(b, []byte("#FF0000")) },
		"png": func(b []byte) bool { _, err := png.Decode(bytes.NewReader(b)); return err == nil },
	} {
		out := filepath.Join(dir, format+".zip")
		if err := s.ExportSelectionZip(out, format, 1); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.OpenReader(out)
		if err != nil {
			t.Fatal(err)
		}
		rc, _ := zr.File[0].Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		zr.Close()
		if len(zr.File) != 2 || !strings.HasSuffix(zr.File[0].Name, "."+format) || !check(data) {
			t.Errorf("%s zip: %d entries, first %q", format, len(zr.File), zr.File[0].Name)
		}
	}
}

func TestExportSelectionPDFHasOnePageSizedPerLayer(t *testing.T) {
	s, dir := batchSession(t)
	s.sel = []string{"b", "a"}
	out := filepath.Join(dir, "pages.pdf")
	if err := s.ExportSelectionPDF(out, 2); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	info := readPDF(t, data)
	if len(info.pages) != 2 || info.pages[0] != [2]float64{80, 60} || info.pages[1] != [2]float64{200, 120} {
		t.Fatalf("pages %v, want 80x60 then 200x120 in selection order", info.pages)
	}
	// Page 1 is the red layer at 2x: 160x120 pixels of FF0000.
	if len(info.images[0]) != 160*120*3 || info.images[0][0] != 0xFF || info.images[0][1] != 0 {
		t.Fatalf("first page image is not the red layer at export scale")
	}
}

func TestExportSlidesPDFUsesFrameSizes(t *testing.T) {
	s, dir := batchSession(t)
	out := filepath.Join(dir, "slides.pdf")
	if err := s.ExportSlidesPDF(out, 1); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if pages := readPDF(t, data).pages; len(pages) != 2 || pages[0] != [2]float64{200, 120} || pages[1] != [2]float64{80, 60} {
		t.Fatalf("slide pages %v, want the two frames", pages)
	}
}

func TestExportPDFOfTheWholeDocumentIsOnePage(t *testing.T) {
	s, dir := batchSession(t)
	out := filepath.Join(dir, "doc.pdf")
	if err := s.ExportImage(out, 1); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if pages := readPDF(t, data).pages; len(pages) != 1 || pages[0] != [2]float64{380, 350} {
		t.Fatalf("pages %v, want one 380x350 page", pages)
	}
}

func TestBatchExportsRejectEmptyInput(t *testing.T) {
	s, dir := batchSession(t)
	if err := s.ExportSelectionZip(filepath.Join(dir, "x.zip"), "png", 1); err == nil {
		t.Error("zip with no selection should fail")
	}
	if err := s.ExportSelectionPDF(filepath.Join(dir, "x.pdf"), 1); err == nil {
		t.Error("pdf with no selection should fail")
	}
	empty := newSession(pen.NewDocument())
	empty.refresh()
	if err := empty.ExportSlidesPDF(filepath.Join(dir, "y.pdf"), 1); err == nil {
		t.Error("slide pdf with no frames should fail")
	}
	for _, name := range []string{"x.zip", "x.pdf", "y.pdf"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s was written despite the failure", name)
		}
	}
}

func TestCLIExportFormatsAndFailures(t *testing.T) {
	_, dir := batchSession(t)
	src := filepath.Join(dir, "d.pen")
	os.WriteFile(src, []byte(`{"version":"2.22","children":[
		{"type":"frame","id":"a","name":"Card","x":0,"y":0,"width":200,"height":120,"fill":"#3366FF"},
		{"type":"frame","id":"b","name":"Card","x":300,"y":0,"width":80,"height":60,"fill":"#FF0000"}]}`), 0o644)
	ok := func(want string, args ...string) {
		t.Helper()
		if _, code := RunCLI(append([]string{"export", src}, args...)); code != 0 {
			t.Errorf("export %v: exit %d", args, code)
		} else if st, err := os.Stat(filepath.Join(dir, want)); err != nil || st.Size() == 0 {
			t.Errorf("export %v wrote no %s", args, want)
		}
	}
	ok("a.webp", "-f", "webp", "--node", "a", "-o", filepath.Join(dir, "a.webp"))
	ok("noext", "-f", "webp", "-o", filepath.Join(dir, "noext"))
	ok("all.pdf", "-o", filepath.Join(dir, "all.pdf"))
	ok("pages.pdf", "-f", "pdf", "--node", "b,a", "--scale", "1", "-o", filepath.Join(dir, "pages.pdf"))
	ok("layers.zip", "--node", "a,b", "-f", "jpg", "-o", filepath.Join(dir, "layers.zip"))
	ok("slides.pdf", "--slides", "-o", filepath.Join(dir, "slides.pdf"))
	ok("d.pdf", "--slides")

	data, _ := os.ReadFile(filepath.Join(dir, "pages.pdf"))
	if pages := readPDF(t, data).pages; len(pages) != 2 || pages[0] != [2]float64{80, 60} {
		t.Errorf("cli pages %v", pages)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "noext")); !bytes.HasPrefix(b, []byte("RIFF")) {
		t.Error("-f webp without an extension should still write WEBP")
	}

	fails := map[string][]string{
		"unknown format":      {"-f", "tiff", "-o", filepath.Join(dir, "f1")},
		"unknown node":        {"--node", "nope", "-f", "pdf", "-o", filepath.Join(dir, "f2.pdf")},
		"zip without layers":  {"-o", filepath.Join(dir, "f3.zip")},
		"zip of pdf":          {"--node", "a", "-f", "pdf", "-o", filepath.Join(dir, "f4.zip")},
		"bad scale":           {"--scale", "0", "-o", filepath.Join(dir, "f5.png")},
		"slides as svg":       {"--slides", "-f", "svg", "-o", filepath.Join(dir, "f6.svg")},
		"node with slides":    {"--node", "a", "--slides", "-o", filepath.Join(dir, "f7.pdf")},
		"unwritable location": {"-f", "webp", "-o", filepath.Join(dir, "missing", "f8.webp")},
	}
	for name, args := range fails {
		if _, code := RunCLI(append([]string{"export", src}, args...)); code == 0 {
			t.Errorf("%s: want a nonzero exit", name)
		}
	}
}
