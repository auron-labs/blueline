package session

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/markup"
	"bytes"
	"image"
	"image/png"
	"io"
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
	if _, err := s.Export(path, "svg", 0); err != nil {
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
	data, _, err := New(doc).NodeSVG("bar")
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
	if _, err := New(doc).Export(path, "png", 1); err != nil {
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
	data, _, err := New(doc).NodeSVG("turned")
	if err != nil {
		t.Fatal(err)
	}
	if svg := string(data); strings.Index(svg, "transform=\"matrix") > strings.Index(svg, "clip-path=") {
		t.Errorf("the clip does not turn with the frame:\n%s", svg)
	}
}

func TestShadowsFollowShapesAndOutliveClips(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"page","type":"frame","x":0,"y":0,"width":300,"height":200,"layout":"none","fill":"#FFFFFF","children":[
  {"id":"tri","type":"path","x":20,"y":20,"width":40,"height":40,"geometry":"M0 0H40L0 40Z","fill":"#3366FF",
   "effect":{"type":"shadow","offset":{"x":10,"y":10},"blur":0,"color":"#000000"}},
  {"id":"card","type":"frame","x":110,"y":20,"width":40,"height":40,"layout":"none","clip":true,"fill":"#3366FF",
   "effect":{"type":"shadow","offset":{"x":10,"y":10},"blur":0,"color":"#000000"}},
  {"id":"soft","type":"ellipse","x":20,"y":120,"width":60,"height":60,"fill":"#3366FF",
   "effect":{"type":"shadow","offset":{"x":20,"y":0},"blur":8,"color":"#000000"}},
  {"id":"dent","type":"ellipse","x":130,"y":120,"width":60,"height":60,"fill":"#3366FF",
   "effect":{"type":"shadow","shadowType":"inner","offset":{"x":12,"y":0},"blur":4,"color":"#000000"}},
  {"id":"thin","type":"group","x":220,"y":110,"width":60,"height":40,
   "effect":{"type":"shadow","offset":{"x":0,"y":30},"blur":16,"color":"#000000"},"children":[
    {"id":"line","type":"rectangle","x":0,"y":10,"width":60,"height":2,"fill":"#3366FF"}]},
  {"id":"veil","type":"group","x":220,"y":30,"width":40,"height":40,
   "effect":{"type":"shadow","offset":{"x":0,"y":45},"blur":0,"color":"#000000"},"children":[
    {"id":"glass","type":"ellipse","x":0,"y":0,"width":40,"height":40,"fill":"#3366FF22",
     "effect":{"type":"shadow","shadowType":"inner","offset":{"x":30,"y":0},"blur":0,"color":"#000000"}}]}]}]}`), t.TempDir())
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
	// The bounds of the red channel, which the shadows darken.
	const black, fill, white = 0x20, 0x33, 0xff
	for _, c := range []struct {
		what     string
		x, y     int
		from, to uint32
	}{
		{"the corner of the box the triangle leaves empty", 58, 58, white, white},
		{"beside the triangle, where the offset takes its shadow", 48, 45, 0, black},
		{"beside the clipped card", 155, 45, 0, black},
		{"deep in the blurred shadow", 90, 150, 0, black},
		{"the soft edge of the blurred shadow", 100, 150, 0x50, 0xb0},
		{"the corner of the box the soft shadow leaves empty", 98, 178, 0xf8, white},
		{"inside the dented edge", 134, 150, 0, black},
		{"the middle of the dented ellipse", 165, 150, fill, fill},
		{"outside the dented ellipse", 128, 150, white, white},
		{"under the thin line, where its shadow falls", 250, 151, 0xc0, 0xf4},
		// The fill alone would cast 0xdd.
		{"the group's shadow of the translucent ellipse's inner shadow", 225, 95, 0xb0, 0xd0},
	} {
		r, _, _, _ := img.At(c.x, c.y).RGBA()
		if r>>8 < c.from || r>>8 > c.to {
			t.Errorf("%s: pixel = %v", c.what, img.At(c.x, c.y))
		}
	}
}

// The pictures of an export are turned into pixels while the next are
// painted, so a layer painted in two of them must not share an offscreen
// canvas between them. Under -race a shared one is reported.
func TestExportSelectionOfOverlappingShadowedLayers(t *testing.T) {
	const effects = `"effect":[{"type":"shadow","offset":{"x":6,"y":6},"blur":8,"color":"#000000"},{"type":"blur","radius":2}]`
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"group","type":"group","x":0,"y":0,"width":80,"height":80,"children":[
  {"id":"a","type":"ellipse","x":0,"y":0,"width":60,"height":60,"fill":"#3366FF",`+effects+`},
  {"id":"b","type":"ellipse","x":20,"y":20,"width":60,"height":60,"fill":"#AA0000",`+effects+`}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if err := s.SelectByID([]string{"group", "a", "b"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.zip")
	if _, err := s.ExportSelectionZip(path, "png", 1); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = archive.Close() }()
	layers := s.SelectionNodes()
	if len(archive.File) != len(layers) {
		t.Fatalf("%d pictures of %d layers", len(archive.File), len(layers))
	}
	for i, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		alone, _, err := s.LayerBytes(layers[i], "png", 1)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, alone) {
			t.Errorf("%s differs from the layer exported alone", f.Name)
		}
	}
}

// The canvas rounds a box's corners as its fill does, and an inner shadow
// stays within that.
func TestInnerShadowStaysInsideTheFill(t *testing.T) {
	shot := func(effect string) image.Image {
		doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"uneven","type":"rectangle","x":0,"y":0,"width":70,"height":60,"cornerRadius":[0,30,4,16],"fill":"#3366FF"`+effect+`}]}`), t.TempDir())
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
		return img
	}
	plain := shot("")
	shaded := shot(`,"effect":{"type":"shadow","shadowType":"inner","offset":{"x":6,"y":6},"blur":4,"color":"#000000"}`)
	changed := 0
	for y := range plain.Bounds().Dy() {
		for x := range plain.Bounds().Dx() {
			_, _, _, before := plain.At(x, y).RGBA()
			_, _, _, after := shaded.At(x, y).RGBA()
			if before == 0 && after != 0 {
				t.Fatalf("the shadow paints outside the fill at %d,%d", x, y)
			}
			if plain.At(x, y) != shaded.At(x, y) {
				changed++
			}
		}
	}
	if changed == 0 {
		t.Error("the inner shadow paints nothing")
	}
}
