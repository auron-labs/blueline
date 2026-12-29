package session

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/session/imageenc"
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A picture large enough to be painted in bands shows what painting it whole
// does: text, shadows and shapes across the bands' edges, a transparent part
// below opaque bands, and blurs, which cannot be painted in bands.
func TestLargeExportMatchesWholePicture(t *testing.T) {
	defer func(n, least int) { bandPixels, minBandPixels = n, least }(bandPixels, minBandPixels)
	bandPixels = 100_000
	for name, effect := range map[string]string{
		"shadow":          `{"type":"drop_shadow","offset":{"x":0,"y":8},"blur":20,"color":"#00000080"}`,
		"layer blur":      `{"type":"layer_blur","radius":12}`,
		"background blur": `{"type":"background_blur","radius":12}`,
		"noise":           `{"type":"noise","size":1.5,"color":"#000000"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var rows strings.Builder
			for i := range 11 {
				fmt.Fprintf(&rows, `,{"id":"t%d","type":"text","x":20,"y":%d,"content":"Row %d of many","fontSize":17,"fill":"#223344"}`, i, i*50, i)
			}
			d, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":300,"height":560,"fill":"#FFFFFF","children":[
  {"id":"tall","type":"ellipse","x":60,"y":20,"width":180,"height":500,"fill":"#3366FF"}`+rows.String()+`,
  {"id":"card","type":"rectangle","x":100,"y":120,"width":80,"height":340,"cornerRadius":17,"fill":"#FFEE0080","effect":`+effect+`}]},
 {"id":"below","type":"rectangle","x":20,"y":580,"width":60,"height":20,"fill":"#00AA00"}]}`), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			s := New(d)
			data, err := s.SelectionPNG(2)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			minBandPixels = 1 << 30
			whole := New(d).renderRegion(s.documentBox(), 2)
			minBandPixels = 1
			if banded := s.renderRegion(s.documentBox(), 2); !bytes.Equal(banded.Pix, whole.Pix) {
				t.Error("the picture painted in bands differs from the one painted whole")
			}
			// A scale that is not whole puts the bands' edges between units.
			minBandPixels = 1 << 30
			fractional := New(d).renderRegion(s.documentBox(), 1.5)
			minBandPixels = 1
			if banded := New(d).renderRegion(s.documentBox(), 1.5); !bytes.Equal(banded.Pix, fractional.Pix) {
				t.Error("at scale 1.5 the picture painted in bands differs from the one painted whole")
			}
			minBandPixels = 1
			var direct bytes.Buffer
			if err := png.Encode(&direct, whole); err != nil {
				t.Fatal(err)
			}
			want, err := png.Decode(&direct)
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds() != want.Bounds() {
				t.Fatalf("picture is %v, want %v", img.Bounds(), want.Bounds())
			}
			if !bytes.Equal(pixelsOf(img), pixelsOf(want)) {
				t.Fatal("the export differs from the picture painted whole")
			}

			file := filepath.Join(t.TempDir(), "page.jpg")
			if _, err := s.ExportFile(file, 2); err != nil {
				t.Fatal(err)
			}
			data, err = os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if img, err = jpeg.Decode(bytes.NewReader(data)); err != nil {
				t.Fatal(err)
			}
			direct.Reset()
			if err := jpeg.Encode(&direct, imageenc.OnWhite(whole), &jpeg.Options{Quality: imageenc.JPEGQuality}); err != nil {
				t.Fatal(err)
			}
			if want, err = jpeg.Decode(&direct); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(pixelsOf(img), pixelsOf(want)) {
				t.Fatal("the JPEG differs from the picture painted whole")
			}
		})
	}
}

// Every file of a multi-file export is the layer it is named after, however
// many are painted and encoded at once.
func TestSlidesExportEachFrame(t *testing.T) {
	const frames = 9
	var doc strings.Builder
	for i := range frames {
		fmt.Fprintf(&doc, `,{"id":"f%d","type":"frame","name":"Frame %d","layout":"none","x":%d,"y":0,"width":%d,"height":80,"fill":"#FFFFFF","children":[
 {"id":"t%d","type":"text","x":5,"y":5,"content":"Number %d","fontSize":14,"fill":"#222222"},
 {"id":"b%d","type":"rectangle","x":10,"y":30,"width":40,"height":30,"fill":"#3366FF","effect":{"type":"layer_blur","radius":6}}]}`, i, i, i*200, 100+i, i, i, i)
	}
	d, err := ble.Parse(strings.NewReader(`{"version":"1","children":[`+doc.String()[1:]+`]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(d)
	path := filepath.Join(t.TempDir(), "slides.zip")
	if err := s.ExportSlides(path, 2); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != frames {
		t.Fatalf("%d files, want %d", len(zr.File), frames)
	}
	for i, f := range zr.File {
		if want := fmt.Sprintf("%02d-Frame %d.png", i+1, i); f.Name != want {
			t.Errorf("file %d is %q, want %q", i, f.Name, want)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := png.Decode(r)
		if err != nil {
			t.Fatal(err)
		}
		data, _, err := s.LayerBytes(s.FindPath(fmt.Sprintf("f%d", i)), "png", 2)
		if err != nil {
			t.Fatal(err)
		}
		want, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(pixelsOf(got), pixelsOf(want)) {
			t.Errorf("%s does not show its frame", f.Name)
		}
	}
}

func pixelsOf(img image.Image) []byte {
	out := image.NewNRGBA(img.Bounds())
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out.Pix
}
