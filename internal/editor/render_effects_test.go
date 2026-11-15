package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"image"
	"strings"
	"testing"
)

func effectsRender(t *testing.T, children string, scale float64) *image.RGBA {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":100,"height":100,"fill":"#FFFFFF","children":[`+children+`]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	return exportedPixels(t, s, scale)
}

// row returns the red channel along y for x0..x1.
func row(img *image.RGBA, y, x0, x1 int) []uint8 {
	var out []uint8
	for x := x0; x < x1; x++ {
		out = append(out, img.RGBAAt(x, y).R)
	}
	return out
}

func TestLayerBlurSoftensTheEdgesOfTheNodeAndItsContents(t *testing.T) {
	square := `{"id":"sq","type":"rectangle","x":30,"y":30,"width":40,"height":40,"fill":"#000000"%s}`
	sharp := effectsRender(t, strings.Replace(square, "%s", "", 1), 1)
	blurred := effectsRender(t, strings.Replace(square, "%s", `,"effect":{"type":"blur","radius":12}`, 1), 1)

	if a, b := sharp.RGBAAt(28, 50).R, sharp.RGBAAt(32, 50).R; a != 255 || b != 0 {
		t.Fatalf("unblurred edge is not sharp: %d then %d", a, b)
	}
	// The edge at x=30 becomes a gradient across several pixels.
	steps := 0
	for x := 22; x < 38; x++ {
		if v := blurred.RGBAAt(x, 50).R; v > 20 && v < 235 {
			steps++
		}
	}
	if steps < 6 {
		t.Errorf("blurred edge crosses only %d intermediate pixels: %v", steps, row(blurred, 50, 20, 40))
	}
	if v := blurred.RGBAAt(50, 50).R; v > 10 {
		t.Errorf("centre of the node faded to %d", v)
	}
	if v := blurred.RGBAAt(5, 5).R; v != 255 {
		t.Errorf("far background changed to %d", v)
	}
	// The blur spreads outside the node's box.
	if v := blurred.RGBAAt(24, 50).R; v >= 250 {
		t.Errorf("no blur halo outside the box: %d", v)
	}
}

func TestLayerBlurBlursChildrenAndHonoursOpacity(t *testing.T) {
	group := `{"id":"g","type":"frame","layout":"none","x":20,"y":20,"width":60,"height":60,"opacity":0.5,"effect":{"type":"blur","radius":8},
	  "children":[{"id":"dot","type":"rectangle","x":20,"y":20,"width":20,"height":20,"fill":"#000000"}]}`
	img := effectsRender(t, group, 1)
	if v := img.RGBAAt(50, 50).R; v < 100 || v > 160 {
		t.Errorf("centre of a half-opaque black child over white = %d, want about 128", v)
	}
	// The child's edge at x=40 is soft.
	if r := row(img, 50, 34, 47); r[0] < 200 || r[len(r)-1] > 160 || r[3] == r[9] {
		t.Errorf("child edge not blurred: %v", r)
	}
}

func TestBackgroundBlurSoftensContentBeneathInsideItsShapeOnly(t *testing.T) {
	under := `{"id":"half","type":"rectangle","x":0,"y":0,"width":50,"height":100,"fill":"#000000"}`
	glass := `{"id":"glass","type":"rectangle","x":20,"y":20,"width":60,"height":60,"effect":{"type":"background_blur","radius":16}}`
	sharp := effectsRender(t, under, 1)
	img := effectsRender(t, under+","+glass, 1)

	if a, b := sharp.RGBAAt(48, 50).R, sharp.RGBAAt(52, 50).R; a != 0 || b != 255 {
		t.Fatalf("fixture edge not sharp: %d %d", a, b)
	}
	// Inside the glass the black/white edge at x=50 becomes a gradient.
	inside := row(img, 50, 36, 64)
	steps := 0
	for _, v := range inside {
		if v > 20 && v < 235 {
			steps++
		}
	}
	if steps < 8 {
		t.Errorf("edge inside the glass only %d soft pixels: %v", steps, inside)
	}
	// Outside the glass (above it) the edge stays sharp and untouched.
	for _, y := range []int{5, 95} {
		if a, b := img.RGBAAt(48, y).R, img.RGBAAt(52, y).R; a != 0 || b != 255 {
			t.Errorf("edge outside the glass changed at y=%d: %d %d", y, a, b)
		}
	}
	// Left of the glass the black is untouched.
	if v := img.RGBAAt(10, 50).R; v != 0 {
		t.Errorf("content left of the glass changed: %d", v)
	}
	// Just inside the glass's left edge the content stays dark: no content leaks in from the white side.
	if v := img.RGBAAt(22, 50).R; v > 30 {
		t.Errorf("blur leaked outside content into the glass edge: %d", v)
	}
}

func TestBlurScalesWithExportScale(t *testing.T) {
	square := `{"id":"sq","type":"rectangle","x":30,"y":30,"width":40,"height":40,"fill":"#000000","effect":{"type":"blur","radius":12}}`
	one, two := effectsRender(t, square, 1), effectsRender(t, square, 2)
	// Same document position, twice the pixels: the profile matches.
	for _, x := range []int{24, 28, 30, 32, 36} {
		a, b := int(one.RGBAAt(x, 50).R), int(two.RGBAAt(2*x, 100).R)
		if d := a - b; d > 14 || d < -14 {
			t.Errorf("x=%d: 1x %d vs 2x %d", x, a, b)
		}
	}
}

func TestDropShadowDarkensPixelsOutsideTheShape(t *testing.T) {
	square := `{"id":"sq","type":"rectangle","x":30,"y":30,"width":40,"height":40,"fill":"#FFFFFF"%s}`
	plain := effectsRender(t, strings.Replace(square, "%s", "", 1), 1)
	shadowed := effectsRender(t, strings.Replace(square, "%s", `,"effect":{"type":"shadow","shadowType":"outer","offset":{"x":0,"y":8},"blur":8,"color":"#000000CC"}`, 1), 1)

	// Below the box the shadow falls on the page; above it nothing does.
	if v := plain.RGBAAt(50, 76).R; v != 255 {
		t.Fatalf("page below the unshadowed shape = %d", v)
	}
	if v := shadowed.RGBAAt(50, 76).R; v > 200 {
		t.Errorf("no shadow below the shape: red channel %d", v)
	}
	if v := shadowed.RGBAAt(50, 15).R; v != 255 {
		t.Errorf("shadow reached above the shape: %d", v)
	}
}
