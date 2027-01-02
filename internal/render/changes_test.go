package render

import (
	"blueline/internal/ble"
	"image"
	"math"
	"strings"
	"testing"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// changesDoc has an artboard whose layers show every way a layer is held by
// the ones around it: a plain group, a mask and what it holds, a group with a
// shadow, a turned group, a component with an instance of it, and a second
// top-level layer.
const changesDoc = `{"version":"1","children":[
 {"id":"board","type":"frame","layout":"none","clip":true,"x":0,"y":0,"width":400,"height":300,"fill":"#FFFFFF","children":[
  {"id":"back","type":"rectangle","x":10,"y":10,"width":100,"height":80,"fill":"#3366FF"},
  {"id":"part","type":"group","x":120,"y":40,"width":120,"height":100,"opacity":0.8,"children":[
    {"id":"a","type":"rectangle","x":0,"y":0,"width":60,"height":50,"fill":"#FF8800"},
    {"id":"b","type":"ellipse","x":40,"y":30,"width":80,"height":70,"fill":"#22AA66"}]},
  {"id":"held","type":"group","x":250,"y":20,"width":120,"height":120,"children":[
    {"id":"hole","type":"ellipse","mask":true,"x":10,"y":10,"width":100,"height":100},
    {"id":"behind","type":"rectangle","x":0,"y":0,"width":120,"height":120,"fill":"#AA0000"},
    {"id":"dot","type":"ellipse","x":30,"y":30,"width":60,"height":60,"fill":"#FFFFFF"}]},
  {"id":"lit","type":"group","x":20,"y":160,"width":150,"height":100,"effect":{"type":"shadow","offset":{"x":4,"y":4},"blur":6,"color":"#000000"},"children":[
    {"id":"c","type":"rectangle","x":0,"y":0,"width":70,"height":60,"fill":"#8844CC"}]},
  {"id":"turned","type":"group","x":300,"y":170,"width":60,"height":60,"rotation":30,"children":[
    {"id":"d","type":"rectangle","x":0,"y":0,"width":40,"height":40,"fill":"#00AACC"}]},
  {"id":"chip","type":"frame","reusable":true,"layout":"none","x":180,"y":230,"width":50,"height":30,"fill":"#DDDDDD","children":[
    {"id":"mark","type":"ellipse","x":5,"y":5,"width":20,"height":20,"fill":"#CC0066"}]},
  {"id":"placed","type":"ref","ref":"chip","x":240,"y":230},
  {"id":"front","type":"rectangle","x":200,"y":150,"width":90,"height":70,"fill":"#FFCC00","opacity":0.6}]},
 {"id":"other","type":"frame","layout":"none","x":500,"y":0,"width":200,"height":200,"fill":"#EEEEEE","children":[
  {"id":"o","type":"rectangle","x":20,"y":20,"width":50,"height":50,"fill":"#111111"}]}]}`

// relaid is a design laid out, edited and laid out again as a session does.
type relaid struct {
	doc           *ble.Document
	before, after *ble.LaidOut
	touched       map[*ble.Node]ble.Touch
	whole         bool
	extents       *Extents
}

func relay(t *testing.T, edit func(d *ble.Document)) relaid {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(changesDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := ble.NewWorkspace(doc)
	r := relaid{doc: doc, before: doc.Layout(nil), extents: NewExtents()}
	if err := ws.EditSimple("Edit", edit); err != nil {
		t.Fatal(err)
	}
	layers, all := ws.EditedLayers()
	if all {
		t.Fatal("the edit changed more than layers")
	}
	edited := map[*ble.Node]bool{}
	for _, n := range layers {
		edited[n] = true
	}
	r.after = doc.Relayout(nil, r.before, edited)
	r.touched, r.whole = ws.Touched()
	return r
}

func (r relaid) changes(t *testing.T) Change {
	t.Helper()
	c, ok := r.extents.Changes(r.doc, r.before.Shown(), r.after.Shown(), r.touched)
	if !ok {
		t.Fatal("cannot tell what changed")
	}
	return c
}

func set(id, key string, v any) func(d *ble.Document) {
	return func(d *ble.Document) { d.Find(id).Set(key, v) }
}

func TestChangesFindTheLayerAnEditChanged(t *testing.T) {
	for name, c := range map[string]struct {
		edit  func(d *ble.Document)
		layer string // the path of the one layer that changed, "" for several
		moved bool
		shift ble.Point
		area  ble.Rect
	}{
		"a nested layer moved":    {func(d *ble.Document) { d.Find("part").Set("x", 135.); d.Find("part").Set("y", 45.) }, "board/part", true, ble.Point{X: 15, Y: 5}, ble.Rect{X: 120, Y: 40, W: 135, H: 105}},
		"a fill":                  {set("b", "fill", "#000000"), "board/part/b", false, ble.Point{}, ble.Rect{X: 160, Y: 70, W: 80, H: 70}},
		"a size":                  {set("a", "width", 30.), "board/part/a", false, ble.Point{}, ble.Rect{X: 120, Y: 40, W: 60, H: 50}},
		"a layer moved and more":  {func(d *ble.Document) { d.Find("a").Set("x", 5.); d.Find("a").Set("fill", "#000000") }, "board/part/a", false, ble.Point{}, ble.Rect{X: 120, Y: 40, W: 65, H: 50}},
		"a mask":                  {set("hole", "x", 0.), "board/held", false, ble.Point{}, ble.Rect{X: 250, Y: 20, W: 120, H: 120}},
		"a layer a mask holds":    {set("dot", "fill", "#000000"), "board/held/dot", false, ble.Point{}, ble.Rect{X: 280, Y: 50, W: 60, H: 60}},
		"a layer under a shadow":  {set("c", "fill", "#000000"), "board/lit", false, ble.Point{}, ble.Rect{}},
		"a layer in a turned one": {set("d", "fill", "#000000"), "board/turned", false, ble.Point{}, ble.Rect{}},
		"a top-level layer moved": {set("other", "x", 520.), "other", true, ble.Point{X: 20}, ble.Rect{X: 500, Y: 0, W: 220, H: 200}},
		"two layers":              {func(d *ble.Document) { d.Find("back").Set("fill", "#000000"); d.Find("front").Set("x", 210.) }, "", false, ble.Point{}, ble.Rect{X: 10, Y: 10, W: 290, H: 210}},
		"an instance moved":       {set("placed", "x", 250.), "board/placed", true, ble.Point{X: 10}, ble.Rect{X: 240, Y: 230, W: 60, H: 30}},
		"a component":             {set("mark", "fill", "#000000"), "", false, ble.Point{}, ble.Rect{X: 185, Y: 230, W: 105, H: 30}},
	} {
		t.Run(name, func(t *testing.T) {
			r := relay(t, c.edit)
			got := r.changes(t)
			if got.Layer.Path() != c.layer || got.Was.Path() != c.layer {
				t.Fatalf("the layer that changed is %q, before %q, want %q", got.Layer.Path(), got.Was.Path(), c.layer)
			}
			if got.Layer != nil && (got.Layer != r.after.ByPath(c.layer) || got.Was != r.before.ByPath(c.layer)) {
				t.Error("the layers are not those of the two layouts")
			}
			if got.Moved != c.moved || got.Moved && got.Shift != c.shift {
				t.Errorf("moved %v by %v, want %v by %v", got.Moved, got.Shift, c.moved, c.shift)
			}
			// A layer with a shadow or a turn paints past its box.
			if c.area == (ble.Rect{}) {
				paints, ok := r.extents.LayerBounds(r.doc, got.Layer)
				if !ok || paints.Empty() || got.Area.Intersect(paints) != paints {
					t.Errorf("the area %v does not hold where the layer paints, %v", got.Area, paints)
				}
				return
			}
			// A unit around the boxes takes in the edges of what they hold.
			if got.Area != c.area.Inflate(1) {
				t.Errorf("the area is %v, want %v and a unit around it", got.Area, c.area)
			}
		})
	}
}

// A layer laid out again with nothing in it touched paints as it did.
func TestChangesFindNothingWhereNothingIsTouched(t *testing.T) {
	r := relay(t, set("back", "fill", "#000000"))
	if c := r.changes(t); c.Layer.Path() != "board/back" {
		t.Fatalf("the layer that changed is %q", c.Layer.Path())
	}
	// Laid out once more, as for a component it might have an instance of.
	r.before = r.after
	r.after = r.doc.Relayout(nil, r.before, map[*ble.Node]bool{r.doc.Find("board"): true})
	r.touched = nil
	if r.after.ByPath("board") == r.before.ByPath("board") {
		t.Fatal("the artboard was not laid out again")
	}
	if c := r.changes(t); c.Layer != nil || c.Area != (ble.Rect{}) {
		t.Errorf("with nothing touched, %q changed over %v", c.Layer.Path(), c.Area)
	}
}

// Layers that came or went are not an edit of the layers that stayed.
func TestChangesOfLayersThatComeAndGo(t *testing.T) {
	r := relay(t, func(d *ble.Document) {
		d.AddChild(d.Find("part"), ble.NewNode("new", "rectangle", map[string]any{"x": 0., "y": 0., "width": 10., "height": 10., "fill": "#000000"}))
	})
	if !r.whole {
		t.Fatal("an added layer is told as a change of properties")
	}
	// The layer it came to is the one that changed.
	if c := r.changes(t); c.Layer.Path() != "board/part" || c.Moved {
		t.Errorf("the layer that changed is %q, moved %v", c.Layer.Path(), c.Moved)
	}
	r = relay(t, func(d *ble.Document) { d.Find("other").Remove() })
	if _, ok := r.extents.Changes(r.doc, r.before.Shown(), r.after.Shown(), r.touched); ok {
		t.Error("a top-level layer went, and the change was told layer by layer")
	}
}

// paintShares paints the design in shares about layer as the editor's scene
// does: what is below it and above it each into a bitmap, and the layer
// between them, from a picture of it alone when lifted is set.
func paintShares(t *testing.T, r relaid, layer *ble.Expanded, w, h int, lifted bool) (whole, shares *image.RGBA) {
	t.Helper()
	laid := r.after
	view := ble.Rect{W: float64(w), H: float64(h)}
	draw := func(p *ui.Painter, part *Part) {
		DrawPart(r.doc, p, laid.Boxes, laid.Shown(), ble.EstimateMeasurer{}, NewImageCache(), 1, &view, true, r.extents, part)
	}
	paint := func(fn func(p *ui.Painter)) *image.RGBA {
		tt := ui.NewTester(func() {
			ui.Box().Style(s.Width(float32(w)), s.Height(float32(h)), s.Background(s.RGB(240, 240, 244))).Draw(func(p *ui.Painter, _ ui.Rect) { fn(p) })
		}, float32(w), float32(h))
		tt.Frame()
		return tt.Image()
	}
	whole = paint(func(p *ui.Painter) { draw(p, nil) })
	shares = paint(func(p *ui.Painter) {
		all := ui.Rect{W: float32(w), H: float32(h)}
		below, above := ui.NewCanvas(w, h), ui.NewCanvas(w, h)
		below.Draw(p, func(cp *ui.Painter) { draw(cp, &Part{Share: Below, Layer: layer}) })
		above.Draw(p, func(cp *ui.Painter) { draw(cp, &Part{Share: Above, Layer: layer}) })
		apart := &Part{Share: Apart, Layer: layer}
		if lifted {
			bounds, ok := r.extents.LayerBounds(r.doc, layer)
			if !ok {
				t.Fatal("the layer paints nothing")
			}
			x0, y0 := int(math.Floor(bounds.X)), int(math.Floor(bounds.Y))
			lw, lh := int(math.Ceil(bounds.X+bounds.W))-x0, int(math.Ceil(bounds.Y+bounds.H))-y0
			lift := ui.NewCanvas(lw, lh)
			lift.Draw(p, func(cp *ui.Painter) {
				cp.Transform(ui.Translation(float32(-x0), float32(-y0)).Around(0, 0), func() { draw(cp, &Part{Share: Alone, Layer: layer}) })
			})
			apart.Instead = func(p *ui.Painter, _ ui.Rect) {
				p.Image(lift.Bitmap(), ui.Rect{X: float32(x0), Y: float32(y0), W: float32(lw), H: float32(lh)}, ui.FillBox)
			}
		}
		p.Image(below.Bitmap(), all, ui.FillBox)
		draw(p, apart)
		p.Image(above.Bitmap(), all, ui.FillBox)
	})
	return whole, shares
}

// Painted in shares about any layer that can be painted apart, a design looks
// as it does painted at once: within a shade, as the shares are bitmaps laid
// over each other.
func TestSharesPaintWhatPaintingAtOnceDoes(t *testing.T) {
	r := relay(t, set("back", "fill", "#3366FF"))
	for _, path := range []string{"board", "board/back", "board/part", "board/part/a", "board/held/behind", "board/held/dot", "board/lit", "board/turned", "board/placed", "board/front", "other", "other/o"} {
		for _, lifted := range []bool{false, true} {
			layer := r.after.ByPath(path)
			if layer == nil {
				t.Fatalf("no layer %s", path)
			}
			whole, shares := paintShares(t, r, layer, 720, 300, lifted)
			if mean, worst := difference(whole, shares, whole.Bounds()); worst > 2 {
				t.Errorf("about %s (from a picture of it: %v), the shares differ from the whole by %d at most, %.4f a channel", path, lifted, worst, mean)
			}
			if blank, _ := difference(whole, image.NewRGBA(whole.Bounds()), whole.Bounds()); blank < 20 {
				t.Fatal("nothing was painted")
			}
		}
	}
}

// Each share holds its own layers and no others: below and above a layer,
// nothing of the layer itself shows.
func TestSharesPaintEachLayerOnce(t *testing.T) {
	r := relay(t, set("back", "fill", "#3366FF"))
	view := ble.Rect{W: 720, H: 300}
	layer := r.after.ByPath("board/part")
	work := func(share Share) int {
		total := 0
		tt := ui.NewTester(func() {
			ui.Box().Style(s.Width(720), s.Height(300)).Draw(func(p *ui.Painter, _ ui.Rect) {
				total = DrawPart(r.doc, p, r.after.Boxes, r.after.Shown(), ble.EstimateMeasurer{}, NewImageCache(), 1, &view, true, r.extents, &Part{Share: share, Layer: layer}).Work
			})
		}, 720, 300)
		tt.Frame()
		return total
	}
	whole, below, apart, above := work(Whole), work(Below), work(Apart), work(Above)
	// The layers the part is in are gone through in every share.
	if below+apart+above != whole+2*layerWork || apart != 4*layerWork {
		t.Errorf("the shares paint %d, %d and %d layers' worth, the whole %d", below, apart, above, whole)
	}
	if alone := work(Alone); alone != apart {
		t.Errorf("the layer alone is %d layers' worth, apart %d", alone, apart)
	}
}

// stretchesDoc adds to the layers of changesDoc the ones a stretch has to
// take whole or in a set order: a blurred layer with layers in it, and a
// group whose inner shadow goes over what it holds.
var stretchesDoc = strings.Replace(changesDoc, `{"id":"front",`, `{"id":"soft","type":"group","x":40,"y":100,"width":90,"height":60,"effect":{"type":"blur","radius":4},"children":[
    {"id":"s1","type":"rectangle","x":0,"y":0,"width":50,"height":40,"fill":"#118833"},
    {"id":"s2","type":"ellipse","x":30,"y":10,"width":60,"height":50,"fill":"#FF2200"}]},
  {"id":"dented","type":"group","x":330,"y":90,"width":60,"height":60,"effect":{"type":"shadow","shadowType":"inner","offset":{"x":3,"y":3},"blur":4,"color":"#000000"},"children":[
    {"id":"e1","type":"rectangle","x":0,"y":0,"width":60,"height":60,"fill":"#CCCCFF"},
    {"id":"e2","type":"ellipse","x":10,"y":10,"width":40,"height":40,"fill":"#FFFFFF","opacity":0.5}]},
  {"id":"front",`, 1)

// Painted a stretch at a time, each over the ones before, a design is the
// pixels of one paint of it, however long the stretches are.
func TestStretchesPaintWhatOnePaintDoes(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(stretchesDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	laid := doc.Layout(nil)
	const w, h = 720, 300
	for _, view := range []ble.Rect{{W: w, H: h}, {X: 100, Y: 30, W: 300, H: 200}} {
		extents := NewExtents()
		draw := func(p *ui.Painter, part *Part) Painted {
			return DrawPart(doc, p, laid.Boxes, laid.Shown(), ble.EstimateMeasurer{}, NewImageCache(), 1, &view, true, extents, part)
		}
		paint := func(fn func(p *ui.Painter)) *image.RGBA {
			tt := ui.NewTester(func() {
				ui.Box().Style(s.Width(w), s.Height(h), s.Background(s.RGB(240, 240, 244))).Draw(func(p *ui.Painter, _ ui.Rect) { fn(p) })
			}, w, h)
			tt.Frame()
			return tt.Image()
		}
		var whole Painted
		once := paint(func(p *ui.Painter) { whole = draw(p, nil) })
		if blank, _ := difference(once, image.NewRGBA(once.Bounds()), once.Bounds()); blank < 20 || whole.Work == 0 || whole.Next != 0 {
			t.Fatalf("one paint painted %d worth, and is to go on from %d", whole.Work, whole.Next)
		}
		for _, work := range []int{1, 3 * layerWork, 10 * layerWork, 1 << 30} {
			stretches, total := 0, 0
			over := paint(func(p *ui.Painter) {
				stretches, total = 0, 0
				all := ui.Rect{W: w, H: h}
				part := Part{Work: work, Order: &Order{}}
				var done *ui.Canvas
				for {
					stretch, last := part, done
					next := ui.NewCanvas(w, h)
					var found Painted
					next.Draw(p, func(cp *ui.Painter) {
						if last != nil {
							cp.Image(last.Bitmap(), all, ui.FillBox)
						}
						found = draw(cp, &stretch)
					})
					done = next
					stretches++
					total += found.Work
					if found.Next == 0 {
						break
					}
					if found.Next <= part.From || stretches > 1000 {
						t.Fatalf("a stretch from %d is to go on from %d", part.From, found.Next)
					}
					part.From = found.Next
				}
				p.Image(done.Bitmap(), all, ui.FillBox)
			})
			if _, worst := difference(once, over, once.Bounds()); worst != 0 {
				t.Errorf("view %v, in stretches of %d: the pixels differ from one paint's by %d", view, work, worst)
			}
			if total != whole.Work {
				t.Errorf("view %v, in stretches of %d: %d worth painted, one paint paints %d", view, work, total, whole.Work)
			}
			if (work == 1) != (stretches > 15) || (work == 1<<30) != (stretches == 1) {
				t.Errorf("view %v: %d stretches of %d", view, stretches, work)
			}
		}
	}
}

// A share of a design painted a stretch at a time is the share painted at
// once: what is below a layer, and what is above it.
func TestStretchesOfASharePaintTheShare(t *testing.T) {
	r := relay(t, set("back", "fill", "#3366FF"))
	const w, h = 720, 300
	view := ble.Rect{W: w, H: h}
	all := ui.Rect{W: w, H: h}
	for _, path := range []string{"board/part", "board/held/dot", "board/front", "other"} {
		layer := r.after.ByPath(path)
		for _, share := range []Share{Below, Above} {
			paint := func(work int) (*image.RGBA, int) {
				stretches := 0
				tt := ui.NewTester(func() {
					ui.Box().Style(s.Width(w), s.Height(h)).Draw(func(p *ui.Painter, _ ui.Rect) {
						stretches = 0
						part := Part{Share: share, Layer: layer, Work: work, Order: &Order{}}
						var done *ui.Canvas
						for next := -1; next != 0 && stretches < 1000; stretches++ {
							stretch, last := part, done
							canvas := ui.NewCanvas(w, h)
							canvas.Draw(p, func(cp *ui.Painter) {
								if last != nil {
									cp.Image(last.Bitmap(), all, ui.FillBox)
								}
								next = DrawPart(r.doc, cp, r.after.Boxes, r.after.Shown(), ble.EstimateMeasurer{}, NewImageCache(), 1, &view, true, r.extents, &stretch).Next
							})
							done, part.From = canvas, next
						}
						p.Image(done.Bitmap(), all, ui.FillBox)
					})
				}, w, h)
				tt.Frame()
				return tt.Image(), stretches
			}
			once, one := paint(1 << 30)
			over, several := paint(2 * layerWork)
			if _, worst := difference(once, over, once.Bounds()); worst != 0 || one != 1 {
				t.Errorf("share %v about %s: in %d stretches the pixels differ by %d from those of %d", share, path, several, worst, one)
			}
		}
	}
}
