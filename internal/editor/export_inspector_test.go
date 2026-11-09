package editor

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/webp"

	"penpoc/internal/pen"
)

func TestExportSelectedHonoursScaleAndFormat(t *testing.T) {
	s, dir := batchSession(t)
	s.sel = []string{"a"} // 200x120
	for _, tc := range []struct {
		format string
		scale  float64
		w, h   int
		decode func([]byte) (image.Image, error)
	}{
		{"PNG", 3, 600, 360, func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) }},
		{"PNG", 0.5, 100, 60, func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) }},
		{"JPEG", 1, 200, 120, func(b []byte) (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) }},
	} {
		path := filepath.Join(dir, "out."+exportExtensions[tc.format])
		if err := s.exportSelected(path, tc.format, tc.scale); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		img, err := tc.decode(data)
		if err != nil {
			t.Fatalf("%s export does not decode: %v", tc.format, err)
		}
		if b := img.Bounds(); b.Dx() != tc.w || b.Dy() != tc.h {
			t.Fatalf("%s at %vx = %v, want %dx%d", tc.format, tc.scale, b.Size(), tc.w, tc.h)
		}
	}
}

func TestExportSeveralLayersZipsOneFileEach(t *testing.T) {
	s, dir := batchSession(t)
	s.sel = []string{"a", "b"}
	for format, want := range map[string][]string{
		"PNG": {"Card.png", "card-2.png"},
		"SVG": {"Card.svg", "card-2.svg"},
	} {
		path := filepath.Join(dir, "export.zip")
		if err := s.exportSelected(path, format, 2); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range zr.File {
			names = append(names, f.Name)
			if rc, _ := f.Open(); rc != nil {
				if data, _ := io.ReadAll(rc); len(data) == 0 {
					t.Fatalf("%s is empty", f.Name)
				}
				rc.Close()
			}
		}
		zr.Close()
		if !slices.Equal(names, want) {
			t.Fatalf("%s zip entries = %v, want %v", format, names, want)
		}
	}
	pdf := filepath.Join(dir, "export.pdf")
	if err := s.exportSelected(pdf, "PDF", 1); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(pdf)
	if info := readPDF(t, data); len(info.pages) != 2 {
		t.Fatalf("PDF pages = %d, want one per layer", len(info.pages))
	}
}

func TestExportSelectedNeedsASelection(t *testing.T) {
	s, dir := batchSession(t)
	if err := s.exportSelected(filepath.Join(dir, "x.png"), "PNG", 2); err == nil {
		t.Fatal("exporting with nothing selected should fail")
	}
}

func TestExportFileNames(t *testing.T) {
	s, _ := batchSession(t)
	s.sel = []string{"a"}
	one := s.selectionNodes()
	s.sel = []string{"a", "b"}
	two := s.selectionNodes()
	for _, tc := range []struct {
		sel    int
		format string
		want   string
	}{
		{1, "PNG", "Card.png"}, {1, "JPEG", "Card.jpg"}, {1, "SVG", "Card.svg"},
		{2, "WEBP", "export.zip"}, {2, "SVG", "export.zip"}, {2, "PDF", "export.pdf"},
	} {
		sel := one
		if tc.sel == 2 {
			sel = two
		}
		if got := exportFileName(sel, tc.format); got != tc.want {
			t.Errorf("%d layers as %s = %q, want %q", tc.sel, tc.format, got, tc.want)
		}
	}
	if got, want := safeFileName("a/b\\c:d"), "a-b-c-d"; got != want {
		t.Errorf("safeFileName = %q, want %q", got, want)
	}
	if got := safeFileName("  "); got != "layer" {
		t.Errorf("empty name = %q, want a placeholder", got)
	}
}

func TestExportSectionKeepsChoicesAcrossSelections(t *testing.T) {
	s, _ := batchSession(t)
	a := &editorApp{sess: s}
	tt := ui.NewTester(a.view, 1440, 2400)
	if tt.HasText("Format") {
		t.Fatal("export section shown with nothing selected")
	}
	s.sel = []string{"a"}
	tt.Frame()
	if !tt.HasText("2x") {
		t.Fatalf("raster export should offer a scale: %v", tt.Texts())
	}
	for _, step := range []string{"2x", "4x"} {
		if err := tt.Click(step); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("PNG"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("WEBP"); err != nil {
		t.Fatal(err)
	}
	s.sel = []string{"a", "b"}
	tt.Frame()
	if a.exportFormat != "WEBP" || a.exportScale != "4x" || !tt.HasText("4x") {
		t.Fatalf("choices after reselecting = %s %s", a.exportFormat, a.exportScale)
	}
	if err := tt.Click("WEBP"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("SVG"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("4x") {
		t.Fatalf("SVG has no scale: %v", tt.Texts())
	}
}

func TestExportingANestedLayerLeavesOutWhatIsBehindIt(t *testing.T) {
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	dir := t.TempDir()
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[
	 {"type":"frame","id":"screen","x":0,"y":0,"width":200,"height":200,"layout":"none","fill":"#FF0000","children":[
	  {"type":"ellipse","id":"dot","x":50,"y":50,"width":100,"height":100,"fill":"#0000FF"}]}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	s.sel = []string{"screen/dot"}
	path := filepath.Join(dir, "dot.png")
	if err := s.exportSelected(path, "PNG", 1); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(0, 0).RGBA(); r>>8 == 255 && g>>8 == 0 && b>>8 == 0 {
		t.Fatalf("the screen behind the layer was exported: %v", img.At(0, 0))
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("the corner outside the ellipse has alpha %d, want 0", a>>8)
	}
}

// exportFixture exports the layer "shape" of a 40x40 document holding fill
// as a 40x40 ellipse or rectangle, in format, and decodes the result.
func exportFixture(t *testing.T, shape, fill, format string) image.Image {
	t.Helper()
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	dir := t.TempDir()
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[
	 {"type":"`+shape+`","id":"shape","x":0,"y":0,"width":40,"height":40,"fill":"`+fill+`"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	s.sel = []string{"shape"}
	path := filepath.Join(dir, "out."+format)
	if err := s.exportSelected(path, strings.ToUpper(format), 1); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var img image.Image
	switch format {
	case "webp":
		img, err = webp.Decode(f)
	case "jpeg":
		img, err = jpeg.Decode(f)
	default:
		img, err = png.Decode(f)
	}
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestPNGAndWEBPExportsKeepTransparency(t *testing.T) {
	for _, format := range []string{"png", "webp"} {
		img := exportFixture(t, "ellipse", "#3366FF", format)
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Errorf("%s corner alpha %d, want 0", format, a>>8)
		}
		if r, g, b, a := img.At(20, 20).RGBA(); a>>8 != 255 || r>>8 != 0x33 || g>>8 != 0x66 || b>>8 != 0xFF {
			t.Errorf("%s centre %02x%02x%02x/%d, want 3366ff/255", format, r>>8, g>>8, b>>8, a>>8)
		}
	}
}

func TestSemiTransparentFillExportsPartialAlphaWithoutFringe(t *testing.T) {
	for _, format := range []string{"png", "webp"} {
		img := exportFixture(t, "rectangle", "#FF000080", format)
		c := color.NRGBAModel.Convert(img.At(20, 20)).(color.NRGBA)
		if c.A < 126 || c.A > 130 || c.R < 253 || c.G > 2 || c.B > 2 {
			t.Errorf("%s 50%% red exported as %+v, want about {255 0 0 128}", format, c)
		}
	}
}

func TestJPEGExportFlattensOnWhite(t *testing.T) {
	img := exportFixture(t, "ellipse", "#3366FF", "jpeg")
	if r, g, b, _ := img.At(0, 0).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("JPEG corner %02x%02x%02x, want white", r>>8, g>>8, b>>8)
	}
}
