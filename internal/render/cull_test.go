package render

import (
	"strings"
	"testing"

	"penpoc/internal/pen"
)

const cullDoc = `{"version":"2.22","children":[
 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":400,"height":200,"fill":"#FFFFFF","children":[
  {"id":"card","type":"rectangle","x":20,"y":20,"width":80,"height":60,"fill":"#3366FF",
   "effect":{"type":"shadow","shadowType":"outer","offset":{"x":30,"y":10},"blur":12,"color":"#000000"}},
  {"id":"tilted","type":"frame","layout":"none","x":150,"y":40,"width":100,"height":50,"rotation":30,"fill":"#FF8800","children":[
    {"id":"tilted-dot","type":"rectangle","x":60,"y":10,"width":30,"height":30,"fill":"#000000"}]},
  {"id":"label","type":"text","x":210,"y":150,"width":40,"height":16,"content":"A long caption that runs past its box","fontSize":14,"fill":"#000000"},
  {"id":"glow","type":"rectangle","x":280,"y":60,"width":40,"height":40,"fill":"#00AA55","effect":{"type":"blur","radius":14}},
  {"id":"far","type":"rectangle","x":360,"y":120,"width":30,"height":30,"fill":"#AA0000"}]}]}`

func TestCullingSkipsOnlyWhatCannotReachTheVisibleRegion(t *testing.T) {
	doc, err := pen.Parse(strings.NewReader(cullDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	laid := doc.Layout(nil)
	culledIn := func(visible pen.Rect, id string) bool {
		st := &drawState{d: doc, boxes: laid.Boxes, zoom: 1, visible: &visible}
		return st.culled(laid.ByPath("page/" + id))
	}
	left := pen.Rect{X: 0, Y: 0, W: 100, H: 200}
	if !culledIn(left, "far") {
		t.Error("an element far outside the region is painted")
	}
	if culledIn(left, "card") {
		t.Error("an element inside the region is skipped")
	}
	// The card's drop shadow reaches 30+12 past its right edge at x=100.
	if culledIn(pen.Rect{X: 120, Y: 0, W: 50, H: 200}, "card") {
		t.Error("an element whose shadow reaches the region is skipped")
	}
	// Overflowing text counts as reaching beyond its box.
	if culledIn(pen.Rect{X: 270, Y: 140, W: 40, H: 40}, "label") {
		t.Error("text whose run can pass its box is skipped")
	}
	// The rotated frame's bounds include its turned corners.
	if culledIn(pen.Rect{X: 150, Y: 100, W: 40, H: 80}, "tilted") {
		t.Error("a rotated element is skipped while its corner is in the region")
	}
	// The blur halo extends the glow past its box.
	if culledIn(pen.Rect{X: 322, Y: 60, W: 30, H: 40}, "glow") {
		t.Error("a blurred element is skipped while its halo is in the region")
	}
}
