package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"fmt"
	"image"
	"slices"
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

func TestNoiseStaysInsideWhatTheLayerPaints(t *testing.T) {
	const full = `,"effect":{"type":"noise","density":1,"color":"#000000"}}`
	// The group turned about its corner still has its circle centred on (50, 50).
	for name, layer := range map[string]string{
		"ellipse":       `{"id":"l","type":"ellipse","x":20,"y":20,"width":60,"height":60,"fill":"#FFFFFF"` + full,
		"group":         `{"id":"l","type":"group","x":20,"y":20,"width":60,"height":60,"children":[{"id":"c","type":"ellipse","x":0,"y":0,"width":60,"height":60,"fill":"#FFFFFF"}]` + full,
		"turned group":  `{"id":"l","type":"group","x":50,"y":7.57,"rotation":45,"width":60,"height":60,"children":[{"id":"c","type":"ellipse","x":0,"y":0,"width":60,"height":60,"fill":"#FFFFFF"}]` + full,
		"unfilled rect": `{"id":"l","type":"rectangle","x":20,"y":20,"width":60,"height":60,"cornerRadius":30` + full,
		"own corners":   `{"id":"l","type":"rectangle","x":20,"y":20,"width":60,"height":60,"cornerRadius":[30,30,30,30.5]` + full,
	} {
		t.Run(name, func(t *testing.T) {
			img := effectsRender(t, layer, 1)
			if v := img.RGBAAt(50, 50).R; v != 0 {
				t.Errorf("centre = %d, want the grain's black", v)
			}
			for _, at := range [][2]int{{23, 23}, {76, 76}, {10, 50}} {
				if v := img.RGBAAt(at[0], at[1]).R; v != 255 {
					t.Errorf("pixel %v outside the shape = %d", at, v)
				}
			}
		})
	}
}

func TestNoiseDensitySetsTheShareOfGrains(t *testing.T) {
	layer := `{"id":"l","type":"rectangle","x":0,"y":0,"width":100,"height":100,"effect":{"type":"noise","size":%s,"density":%s,"color":"#000000"}}`
	painted := func(size, density string) (black int, levels map[uint8]bool) {
		img := effectsRender(t, fmt.Sprintf(layer, size, density), 1)
		levels = map[uint8]bool{}
		for y := range 100 {
			for x := range 100 {
				v := img.RGBAAt(x, y).R
				levels[v] = true
				if v == 0 {
					black++
				}
			}
		}
		return black, levels
	}
	if n, levels := painted("1", "0"); n != 0 || len(levels) != 1 {
		t.Errorf("density 0: %d black pixels, levels %v", n, levels)
	}
	if n, _ := painted("1", "1"); n != 100*100 {
		t.Errorf("density 1: %d black pixels, want all", n)
	}
	if n, _ := painted("1", "0.2"); n < 1800 || n > 2200 {
		t.Errorf("density 0.2: %d black pixels of 10000", n)
	}
	// Grains under a pixel are an even tint.
	if _, levels := painted("0.25", "0.5"); len(levels) != 1 || levels[0] || levels[255] {
		t.Errorf("fine grain is not an even grey: %v", levels)
	}
}

// A layer too long for one canvas is masked where it shows, at full density.
func TestNoiseOfALongShapedLayerStaysInsideItsPaint(t *testing.T) {
	const layer = `{"id":"l","type":"group","x":0,"y":0,"width":9000,"height":100%s,"children":[
	 {"id":"e","type":"ellipse","x":20,"y":20,"width":60,"height":60,"fill":"#FF8800"},
	 {"id":"far","type":"rectangle","x":8999,"y":0,"width":1,"height":1,"fill":"#FF8800"}]}`
	plain := effectsRender(t, fmt.Sprintf(layer, ""), 1)
	grainy := effectsRender(t, fmt.Sprintf(layer, `,"effect":{"type":"noise","density":1,"color":"#000000"}`), 1)
	for y := range 100 {
		for x := range 100 {
			was, is := plain.RGBAAt(x, y), grainy.RGBAAt(x, y)
			if was.G == 255 && is != was || was.G == 0x88 && is.R != 0 {
				t.Fatalf("pixel (%d, %d) is %v over %v", x, y, is, was)
			}
		}
	}
}

func TestNoiseIgnoresWhatDoesNotPaintIt(t *testing.T) {
	const layer = `{"id":"l","type":"rectangle","x":20,"y":20,"width":60,"height":60,"fill":"#FF8800","effect":[%s]}`
	want := effectsRender(t, fmt.Sprintf(layer, `{"type":"noise","color":"#000000"}`), 1)
	for name, effects := range map[string]string{
		// The fill covers this shadow.
		"another effect before it":  `{"type":"shadow","color":"#000000"},{"type":"noise","color":"#000000"}`,
		"an unresolvable density":   `{"type":"noise","density":"$missing","color":"#000000"}`,
		"a noise of no grain first": `{"type":"noise","density":0},{"type":"noise","color":"#000000"}`,
	} {
		if got := effectsRender(t, fmt.Sprintf(layer, effects), 1); !slices.Equal(got.Pix, want.Pix) {
			t.Errorf("%s changes the grain", name)
		}
	}
}

func TestNoiseFollowsWhatTheLayerPaintsAtThisSize(t *testing.T) {
	const noise = `,"effect":{"type":"noise","density":1,"color":"#000000"}}`
	// A note's corners are its own, not cornerRadius.
	note := effectsRender(t, `{"id":"n","type":"note","x":20,"y":20,"width":60,"height":60`+noise, 1)
	if corner, centre := note.RGBAAt(20, 20).R, note.RGBAAt(50, 50).R; corner != 255 || centre != 0 {
		t.Errorf("note: corner %d, centre %d; want grain inside its rounded corners only", corner, centre)
	}
	// Text shown as bars has none.
	text := `{"id":"t","type":"text","x":4,"y":20,"content":"Too small to read","fontSize":12,"fill":"#FF0000"`
	if got := effectsRender(t, text+noise, 0.25); !slices.Equal(got.Pix, effectsRender(t, text+`}`, 0.25).Pix) {
		t.Error("greeked text has grain")
	}
}
