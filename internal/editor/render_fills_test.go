package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// renderNode draws a document made of one 100x100 rectangle with the given
// fill JSON and returns the pixels at 1x.
func renderNode(t *testing.T, dir, fill string) *image.RGBA {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"r","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":`+fill+`}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	images := render.NewImageCache()
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(100), s.Height(100)).Draw(func(p *ui.Painter, _ ui.Rect) {
			laid := doc.Layout(ble.EstimateMeasurer{})
			boxes, roots := laid.Boxes, laid.Roots
			render.Draw(doc, p, boxes, roots, ble.EstimateMeasurer{}, images, 1)
		})
	}, 100, 100)
	tt.Frame()
	return tt.Image()
}

func isColor(c color.RGBA, r, g, b uint8) bool { //nolint:unparam // test helper kept general
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(c.R, r) < 40 && d(c.G, g) < 40 && d(c.B, b) < 40
}

func gradient(rotation int, extra string) string {
	return fmt.Sprintf(`{"type":"gradient","gradientType":"linear","rotation":%d%s,"colors":[{"color":"#FF0000","position":0},{"color":"#0000FF","position":1}]}`, rotation, extra)
}

func TestLinearGradientRotationAndSize(t *testing.T) {
	dir := t.TempDir()
	right := renderNode(t, dir, gradient(270, ""))
	if !isColor(right.RGBAAt(4, 50), 255, 0, 0) || !isColor(right.RGBAAt(95, 50), 0, 0, 255) {
		t.Errorf("rotation 270 (towards the right): %v .. %v", right.RGBAAt(4, 50), right.RGBAAt(95, 50))
	}
	left := renderNode(t, dir, gradient(90, ""))
	if !isColor(left.RGBAAt(4, 50), 0, 0, 255) || !isColor(left.RGBAAt(95, 50), 255, 0, 0) {
		t.Errorf("rotation 90 (towards the left): %v .. %v", left.RGBAAt(4, 50), left.RGBAAt(95, 50))
	}
	short := renderNode(t, dir, gradient(270, `,"size":{"width":1,"height":0.5}`))
	if !isColor(short.RGBAAt(15, 50), 255, 0, 0) || !isColor(short.RGBAAt(85, 50), 0, 0, 255) || !isColor(short.RGBAAt(50, 50), 128, 0, 128) {
		t.Errorf("half-length line: %v %v %v", short.RGBAAt(15, 50), short.RGBAAt(50, 50), short.RGBAAt(85, 50))
	}
	moved := renderNode(t, dir, gradient(270, `,"center":{"x":0.75,"y":0.5}`))
	if !isColor(moved.RGBAAt(20, 50), 255, 0, 0) || !isColor(moved.RGBAAt(75, 50), 128, 0, 128) {
		t.Errorf("centre moved right: %v %v", moved.RGBAAt(20, 50), moved.RGBAAt(75, 50))
	}
}

func TestRadialGradientEllipse(t *testing.T) {
	fill := func(extra string) string {
		return `{"type":"gradient","gradientType":"radial","size":{"width":1,"height":0.4}` + extra +
			`,"colors":[{"color":"#FF0000","position":0},{"color":"#0000FF","position":1}]}`
	}
	flat := renderNode(t, t.TempDir(), fill(""))
	if !isColor(flat.RGBAAt(50, 50), 255, 0, 0) || !isColor(flat.RGBAAt(50, 85), 0, 0, 255) || isColor(flat.RGBAAt(85, 50), 0, 0, 255) {
		t.Errorf("wide ellipse: centre %v, below %v, right %v", flat.RGBAAt(50, 50), flat.RGBAAt(50, 85), flat.RGBAAt(85, 50))
	}
	turned := renderNode(t, t.TempDir(), fill(`,"rotation":90`))
	if !isColor(turned.RGBAAt(85, 50), 0, 0, 255) || isColor(turned.RGBAAt(50, 85), 0, 0, 255) {
		t.Errorf("turned ellipse: right %v, below %v", turned.RGBAAt(85, 50), turned.RGBAAt(50, 85))
	}
}

func writeTwoTonePNG(t *testing.T, dir string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			if x < 20 {
				img.Set(x, y, color.RGBA{255, 0, 0, 255})
			} else {
				img.Set(x, y, color.RGBA{0, 0, 255, 255})
			}
		}
	}
	f, err := os.Create(filepath.Join(dir, "two.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestImageFillCropAndOpacity(t *testing.T) {
	dir := t.TempDir()
	writeTwoTonePNG(t, dir)
	whole := renderNode(t, dir, `{"type":"image","url":"./two.png","mode":"stretch"}`)
	if !isColor(whole.RGBAAt(10, 50), 255, 0, 0) || !isColor(whole.RGBAAt(90, 50), 0, 0, 255) {
		t.Fatalf("uncropped: %v %v", whole.RGBAAt(10, 50), whole.RGBAAt(90, 50))
	}
	right := renderNode(t, dir, `{"type":"image","url":"./two.png","mode":"stretch","transform":[2,0,0,1,-1,0]}`)
	if !isColor(right.RGBAAt(10, 50), 0, 0, 255) || !isColor(right.RGBAAt(90, 50), 0, 0, 255) {
		t.Errorf("right-half crop: %v %v", right.RGBAAt(10, 50), right.RGBAAt(90, 50))
	}
	// Pushed right by half the box, the red half of the image fills the right side.
	shifted := renderNode(t, dir, `{"type":"image","url":"./two.png","mode":"stretch","transform":[1,0,0,1,0.5,0]}`)
	if !isColor(shifted.RGBAAt(90, 50), 255, 0, 0) {
		t.Errorf("image pushed right by half: %v", shifted.RGBAAt(90, 50))
	}
	faded := renderNode(t, dir, `{"type":"image","url":"./two.png","mode":"stretch","opacity":0.5}`)
	if c := faded.RGBAAt(10, 50); c.G < 60 || c.G > 200 {
		t.Errorf("half-opacity red over the white canvas: %v", c)
	}
}
