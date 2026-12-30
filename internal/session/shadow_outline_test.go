package session

import (
	"blueline/internal/ble"
	"strings"
	"testing"
)

// A blurred inner shadow holds the layer's outline to clip itself by while the
// layer is painted offscreen, elsewhere, to be blurred: the outline must stay
// where the layer is.
func TestInnerShadowIsClippedWhereTheLayerIs(t *testing.T) {
	for _, shape := range []string{
		`"type":"ellipse"`,
		`"type":"path","geometry":"M0 0L100 0L100 100L0 100Z"`,
	} {
		doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":600,"height":500,"fill":"#FFFFFF","children":[
		  {"id":"dent",`+shape+`,"x":300,"y":200,"width":200,"height":200,"fill":"#FF0000",
		   "effect":{"type":"shadow","shadowType":"inner","offset":{"x":0,"y":30},"blur":8,"color":"#000000"}}]}]}`), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		img := New(doc).renderRegion(ble.Rect{W: 600, H: 500}, 1)
		if shaded := img.RGBAAt(400, 212); shaded.R > 40 {
			t.Errorf("%s: under the top edge is %v, want it in shadow", shape, shaded)
		}
		if lit := img.RGBAAt(400, 330); lit.R != 255 || lit.G != 0 {
			t.Errorf("%s: the middle is %v, want the fill", shape, lit)
		}
		if outside := img.RGBAAt(400, 190); outside.G != 255 {
			t.Errorf("%s: above the layer is %v, want the page", shape, outside)
		}
	}
}
