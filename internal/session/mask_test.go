package session

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"image"
	"strings"
	"testing"
)

// maskDoc holds a disc that masks a square covering it, a turned mask over a
// second square, and a square after the group that no mask holds.
const maskDoc = `{"version":"1","children":[
 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":300,"height":100,"fill":"#FFFFFF","children":[
  {"id":"cat","type":"group","x":0,"y":0,"width":300,"height":100,"children":[
   {"id":"under","type":"rectangle","x":0,"y":0,"width":10,"height":10,"fill":"#00FF00"},
   {"id":"disc","type":"ellipse","mask":true,"x":10,"y":10,"width":80,"height":80,"fill":"#0000FF"},
   {"id":"patch","type":"rectangle","x":50,"y":0,"width":80,"height":100,"fill":"#FF0000",
    "effect":{"type":"noise","pattern":"fibers","size":2,"color":"#00000060"}},
   {"id":"tilt","type":"path","mask":true,"rotation":90,"x":200,"y":10,"width":40,"height":60,"geometry":"M0 0H40V60H0Z"},
   {"id":"band","type":"rectangle","x":120,"y":0,"width":100,"height":100,"fill":"#FF0000"}]},
  {"id":"after","type":"rectangle","x":280,"y":0,"width":20,"height":100,"fill":"#00FF00"}]}]}`

func maskSession(t *testing.T) *Session {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(maskDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(doc)
}

func TestMaskHoldsTheLayersAfterItToItsOutline(t *testing.T) {
	img := maskSession(t).renderRegion(ble.Rect{W: 300, H: 100}, 1)
	red := func(x, y int) bool { c := img.RGBAAt(x, y); return c.R > 100 && c.G < 90 && c.B < 90 }
	white := func(x, y int) bool { c := img.RGBAAt(x, y); return c.R == 255 && c.G == 255 && c.B == 255 }
	if c := img.RGBAAt(5, 5); c.G != 255 || c.R != 0 {
		t.Errorf("a layer before the mask is cut: %v", c)
	}
	if c := img.RGBAAt(30, 50); c.B != 255 || c.R != 0 {
		t.Errorf("the mask does not paint its fill: %v", c)
	}
	if !red(70, 50) || !white(88, 12) || !white(110, 50) {
		t.Errorf("patch inside %v, at the disc's corner %v, past it %v", img.RGBAAt(70, 50), img.RGBAAt(88, 12), img.RGBAAt(110, 50))
	}
	// Turned a quarter about its corner the second mask covers 140..200 by 10..50.
	if !red(150, 30) || !red(195, 45) || !white(130, 30) || !white(150, 60) || !white(210, 30) {
		t.Error("the turned mask does not hold its layer")
	}
	if c := img.RGBAAt(290, 50); c.G != 255 || c.R != 0 {
		t.Errorf("a layer outside the group is cut: %v", c)
	}
}

func TestMaskedRegionMatchesTheWholeRender(t *testing.T) {
	s := maskSession(t)
	whole := s.renderRegion(ble.Rect{W: 300, H: 100}, 1)
	for _, region := range []ble.Rect{{X: 40, W: 60, H: 50}, {X: 60, Y: 50, W: 100, H: 50}} {
		got := s.renderRegion(region, 1)
		want := whole.SubImage(image.Rect(int(region.X), int(region.Y), int(region.X+region.W), int(region.Y+region.H))).(*image.RGBA)
		for y := range int(region.H) {
			for x := range int(region.W) {
				if g, w := got.RGBAAt(x, y), want.RGBAAt(want.Rect.Min.X+x, want.Rect.Min.Y+y); g != w {
					t.Fatalf("region %v differs at (%d,%d): %v, want %v", region, x, y, g, w)
				}
			}
		}
	}
}

func TestMaskInMarkup(t *testing.T) {
	s := maskSession(t)
	box := ble.Rect{W: 300, H: 100}
	data, _ := markup.SVG(s.markupSource(box, s.Layout().Roots))
	svg := string(data)
	if n := strings.Count(svg, `<clipPath id="mask`); n != 2 {
		t.Errorf("%d mask clips, want 2:\n%s", n, svg)
	}
	if !strings.Contains(svg, `<path d="M200 10L200 50L140 50L140 10Z"/>`) {
		t.Errorf("the turned mask is not written where it shows:\n%s", svg)
	}
	export, err := markup.Build(s.markupSource(box, s.Layout().Roots), markup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	page := string(export.Files[export.Main])
	if n := strings.Count(page, "clip-path:path("); n != 2 {
		t.Errorf("%d clipped elements, want 2:\n%s", n, page)
	}
	// In the band's own box, whose left edge is at 120.
	if !strings.Contains(page, "M80 10L80 50L20 50L20 10Z") {
		t.Errorf("the mask is not in the layer's own box:\n%s", page)
	}
}

// What a mask hides neither spills out of a frame nor widens what is drawn.
func TestMaskedLayersDoNotOverflow(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"art","type":"frame","layout":"none","width":100,"height":100,"children":[
	  {"id":"disc","type":"ellipse","mask":true,"x":10,"y":10,"width":80,"height":80,"fill":"#0000FF"},
	  {"id":"patch","type":"rectangle","x":-50,"y":-50,"width":300,"height":300,"fill":"#FF0000"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	root := s.Layout().Roots[0]
	if got := s.Layout().RootOverflowFindings(root); len(got) != 0 {
		t.Errorf("findings = %v", got)
	}
	if got := s.drawnBounds(root); got != (ble.Rect{W: 100, H: 100}) {
		t.Errorf("drawn bounds = %v", got)
	}
}
