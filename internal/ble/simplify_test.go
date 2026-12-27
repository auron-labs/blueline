package ble

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// simplifyDoc is a vertical page holding children, with a gap token that is 8
// in Light mode and 12 in Dark.
func simplifyDoc(t *testing.T, children string, extra string) *Document {
	t.Helper()
	d, err := Parse(strings.NewReader(`{"version":"1",
		"themes":{"mode":["Light","Dark"]},
		"variables":{"gap":{"type":"number","value":[{"value":8,"theme":{"mode":"Light"}},{"value":12,"theme":{"mode":"Dark"}}]}},
		`+extra+`
		"children":[{"id":"page","type":"frame","layout":"vertical","gap":8,"width":200,"children":[`+children+`]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

type modeLayer struct {
	mode int
	id   string
}

// laidOutInEveryMode is the box a full layout gives each layer in each mode.
func laidOutInEveryMode(d *Document) map[modeLayer]Rect {
	out := map[modeLayer]Rect{}
	for i, theme := range d.modeThemes() {
		d.ThemeOverride = theme
		laid := d.Layout(nil)
		d.EachNode(func(n *Node) bool {
			out[modeLayer{i, n.ID}] = laid.Boxes.At(laid.Find(n.ID))
			return true
		})
	}
	d.ThemeOverride = nil
	return out
}

func TestSimplifyRemovesOnlyLayersThatChangeNothing(t *testing.T) {
	text := func(id string) string { return `{"id":"` + id + `","type":"text","content":"` + id + `"}` }
	cases := []struct {
		name, children, extra string
		want                  []string
	}{
		{"wrapper around one layer", `{"id":"frame-1","type":"frame","children":[` + text("a") + `]}`, "", []string{"frame-1"}},
		{"nested wrappers", `{"id":"frame-1","type":"frame","layout":"vertical","children":[{"id":"group-2","type":"group","children":[` + text("a") + `]}]}`, "", []string{"group-2", "frame-1"}},
		{"stack in a stack with the same gap", `{"id":"frame-1","type":"frame","layout":"vertical","gap":8,"children":[` + text("a") + `,` + text("b") + `]}`, "", []string{"frame-1"}},
		{"stack with another gap", `{"id":"frame-1","type":"frame","layout":"vertical","gap":4,"children":[` + text("a") + `,` + text("b") + `]}`, "", nil},
		{"wrapper with padding", `{"id":"frame-1","type":"frame","padding":4,"children":[` + text("a") + `]}`, "", nil},
		{"wrapper with a fill", `{"id":"frame-1","type":"frame","fill":"#ff0000","children":[` + text("a") + `]}`, "", nil},
		{"wrapper with a disabled fill", `{"id":"frame-1","type":"frame","fill":{"type":"color","color":"#ff0000","enabled":false},"children":[` + text("a") + `]}`, "", []string{"frame-1"}},
		{"wrapper that clips", `{"id":"frame-1","type":"frame","clip":true,"children":[` + text("a") + `]}`, "", nil},
		{"wrapper with opacity", `{"id":"frame-1","type":"frame","opacity":0.5,"children":[` + text("a") + `]}`, "", nil},
		{"wrapper that sets a mode", `{"id":"frame-1","type":"frame","theme":{"mode":"Dark"},"children":[` + text("a") + `]}`, "", nil},
		{"wrapper with a chosen id", `{"id":"header","type":"frame","children":[` + text("a") + `]}`, "", nil},
		{
			"wrapper with a comment", `{"id":"frame-1","type":"frame","children":[` + text("a") + `]}`,
			`"blueline":{"schemaVersion":1,"comments":[{"id":"c1","text":"keep","author":"person","created":"2026-01-01T00:00:00Z","nodeId":"frame-1"}]},`, nil,
		},
		{
			"wrapper with metadata", `{"id":"frame-1","type":"frame","children":[` + text("a") + `]}`,
			`"blueline":{"schemaVersion":1,"layerMetadata":{"frame-1":{"role":{"value":"list","by":"person"}}}},`, nil,
		},
		{"offset group", `{"id":"frame-1","type":"frame","layout":"none","width":100,"height":100,"children":[{"id":"group-2","type":"group","x":20,"children":[{"id":"rectangle-3","type":"rectangle","width":10,"height":10,"fill":"#000000"}]}]}`, "", nil},
		{"spacer", text("a") + `,{"id":"frame-1","type":"frame","height":40},` + text("b"), "", nil},
		{"empty layers", `{"id":"frame-1","type":"frame","layoutPosition":"absolute"},{"id":"rectangle-2","type":"rectangle","layoutPosition":"absolute","width":10,"height":10}`, "", []string{"frame-1", "rectangle-2"}},
		{"stack bound to the same token as its parent", `{"id":"frame-1","type":"frame","layout":"vertical","gap":"$gap","children":[{"id":"frame-2","type":"frame","layout":"vertical","gap":"$gap","children":[` + text("a") + `,` + text("b") + `]}]}`, "", []string{"frame-2"}},
		{"stack whose gap matches in one mode only", `{"id":"frame-1","type":"frame","layout":"vertical","gap":"$gap","children":[` + text("a") + `,` + text("b") + `]}`, "", nil},
		{"component inside", `{"id":"comp","type":"frame","reusable":true,"children":[{"id":"frame-1","type":"frame","children":[` + text("a") + `]}]}`, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := simplifyDoc(t, c.children, c.extra)
			before, err := d.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			boxes := laidOutInEveryMode(d)
			removed, err := d.Simplify(d.FindLocal("page"), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(removed, c.want) {
				t.Fatalf("removed %v, want %v", removed, c.want)
			}
			for _, id := range removed {
				if d.FindLocal(id) != nil {
					t.Errorf("%s is still in the design", id)
				}
			}
			for key, box := range laidOutInEveryMode(d) {
				if box != boxes[key] {
					t.Errorf("%v moved from %+v to %+v", key, boxes[key], box)
				}
			}
			if len(removed) == 0 {
				after, err := d.Bytes()
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(before, after) {
					t.Errorf("nothing was removed but the design changed:\n%s\nwas:\n%s", after, before)
				}
			}
		})
	}
}

func TestSimplifyRejectsALayerInsideAComponent(t *testing.T) {
	d := simplifyDoc(t, `{"id":"comp","type":"frame","reusable":true,"children":[{"id":"frame-1","type":"frame"}]}`, "")
	if _, err := d.Simplify(d.FindLocal("comp"), nil); err == nil {
		t.Fatal("simplifying a component succeeded")
	}
}

func TestSimplifyIsOneUndoStep(t *testing.T) {
	d := simplifyDoc(t, `{"id":"frame-1","type":"frame","children":[{"id":"group-2","type":"group","children":[{"id":"a","type":"text","content":"a"}]}]}`, "")
	before, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	var removed []string
	if err := w.Edit("Simplify", func(d *Document) error {
		removed, err = d.Simplify(d.FindLocal("page"), nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed %v", removed)
	}
	if !w.Undo() {
		t.Fatal("nothing to undo")
	}
	after, err := w.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("undo gave\n%s\nwant\n%s", after, before)
	}
}
