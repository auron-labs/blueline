package session

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportSVGLeavesOutUnselectedLayersInTheBox(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"picked","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"#3366FF"},
 {"id":"overlap","type":"rectangle","x":50,"y":50,"width":100,"height":100,"fill":"#AA0000"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if err := s.SelectByID([]string{"picked"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.svg")
	if err := s.Export(path, "svg", 0); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	svg := strings.ToUpper(string(data))
	if !strings.Contains(svg, "#3366FF") || strings.Contains(svg, "#AA0000") {
		t.Fatalf("export should hold only the selected layer:\n%s", data)
	}
}

// TestCSSTokenSync covers exporting design variables as CSS custom properties.
func TestCSSTokenSync(t *testing.T) {
	dir := t.TempDir()
	d := ble.NewDocument()
	d.SetDir(dir)
	d.Variables = map[string]*ble.Variable{
		"accent": {Type: "color", Value: "#3366FF"},
		"pad":    {Type: "number", Value: 12.0},
	}
	s := New(d)

	h := filepath.Join(dir, "out.html")
	if _, err := s.ExportHTMLAs(h, markup.Options{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(h)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	if !strings.Contains(out, "--accent:#3366FF") || !strings.Contains(out, "--pad:12px") {
		t.Fatalf("html export missing tokens:\n%s", out[:400])
	}
}

func TestNodeSVGOfATurnedLayerShowsAllOfIt(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"bar","type":"rectangle","x":10,"y":20,"width":100,"height":10,"rotation":90,"fill":"#3366FF"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := New(doc).NodeSVG("bar")
	if err != nil {
		t.Fatal(err)
	}
	// Turned a quarter, the bar stands upright.
	if !strings.Contains(string(data), `viewBox="0 0 10 100"`) {
		t.Errorf("%s", data)
	}
}

func TestTurnedFramesClipToTheirTurnedBox(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"page","type":"rectangle","x":0,"y":0,"width":300,"height":300,"fill":"#FFFFFF"},
 {"id":"turned","type":"frame","x":150,"y":50,"width":100,"height":100,"rotation":45,"clip":true,"fill":"#00FF00"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.png")
	if err := New(doc).Export(path, "png", 1); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// Left of where the frame would stand upright.
	if r, g, _, _ := img.At(100, 120).RGBA(); r != 0 || g != 0xffff {
		t.Errorf("pixel = %v", img.At(100, 120))
	}
	data, err := New(doc).NodeSVG("turned")
	if err != nil {
		t.Fatal(err)
	}
	if svg := string(data); strings.Index(svg, "transform=\"matrix") > strings.Index(svg, "clip-path=") {
		t.Errorf("the clip does not turn with the frame:\n%s", svg)
	}
}

func TestShadowsFollowShapesAndOutliveClips(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"page","type":"frame","x":0,"y":0,"width":200,"height":100,"layout":"none","fill":"#FFFFFF","children":[
  {"id":"tri","type":"path","x":20,"y":20,"width":40,"height":40,"geometry":"M0 0H40L0 40Z","fill":"#3366FF",
   "effect":{"type":"shadow","offset":{"x":10,"y":10},"blur":0,"color":"#000000"}},
  {"id":"card","type":"frame","x":110,"y":20,"width":40,"height":40,"layout":"none","clip":true,"fill":"#3366FF",
   "effect":{"type":"shadow","offset":{"x":10,"y":10},"blur":0,"color":"#000000"}}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := New(doc).SelectionPNG(1)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what string
		x, y int
		dark bool
	}{
		{"the corner of the box the triangle leaves empty", 58, 58, false},
		{"beside the triangle, where the offset takes its shadow", 48, 45, true},
		{"beside the clipped card", 155, 45, true},
	} {
		if r, _, _, _ := img.At(c.x, c.y).RGBA(); (r < 0x2000) != c.dark {
			t.Errorf("%s: pixel = %v", c.what, img.At(c.x, c.y))
		}
	}
}
