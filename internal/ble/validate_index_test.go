package ble

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const indexedDoc = `{"version":"1","children":[
	{"id":"comp","type":"frame","reusable":true,"width":100,"height":40,"children":[{"id":"label","type":"text","content":"Hi"}]},
	{"id":"s1","type":"frame","x":0,"y":0,"width":300,"height":300,"children":[
		{"id":"card","type":"frame","width":100,"height":100,"children":[{"id":"t1","type":"text","content":"A"}]},
		{"id":"inst","type":"ref","ref":"comp","x":5,"y":5}]},
	{"id":"s2","type":"frame","x":400,"y":0,"width":300,"height":300,"children":[
		{"id":"r2","type":"rectangle","width":10,"height":10},
		{"id":"inst2","type":"ref","ref":"comp"}]},
	{"id":"s3","type":"frame","x":800,"y":0,"width":300,"height":300,"children":[
		{"id":"r3","type":"rectangle","width":10,"height":10}]}]}`

// Each edit through a workspace validates only what changed. Whether an edit
// is accepted, and the error that rejects it, must be what validating the
// whole document after it says.
func TestIncrementalValidationMatchesFull(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a seeded generator makes a failure repeatable
			d, err := Parse(strings.NewReader(indexedDoc), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			w := NewWorkspace(d)
			fresh := 0
			for step := range 60 {
				edit := randomValidationEdit(rng, &fresh)
				want := edit.fn(d.Clone()).Validate()
				got := w.Edit(edit.name, func(d *Document) error { edit.fn(d); return nil })
				if errorText(got) != errorText(want) {
					t.Fatalf("step %d, %s: edit returned %v, a full validation says %v", step, edit.name, got, want)
				}
				if err := d.Validate(); err != nil {
					t.Fatalf("step %d, %s: the document no longer validates: %v", step, edit.name, err)
				}
			}
		})
	}
}

// cycleName is the component a cycle error names: whichever of the cycle's
// components the check reached first, which map order decides.
var cycleName = regexp.MustCompile(`^component ".*" instantiates itself \(cycle\)$`)

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return cycleName.ReplaceAllString(err.Error(), `component instantiates itself (cycle)`)
}

type validationEdit struct {
	name string
	fn   func(d *Document) *Document
}

// randomValidationEdit is an edit to one layer that may break an invariant
// across layers: a duplicate id, a ref to a missing or non-reusable node, or a
// component cycle.
func randomValidationEdit(rng *rand.Rand, fresh *int) validationEdit {
	layers := []string{"s1", "s2", "s3"}
	layer := layers[rng.IntN(len(layers))]
	other := layers[rng.IntN(len(layers))]
	add := func(d *Document, parent string, n *Node) *Document {
		if p := d.Find(parent); p != nil {
			d.AddChild(p, n)
		}
		return d
	}
	nextID := func() string { *fresh++; return fmt.Sprintf("n%d", *fresh) }
	switch rng.IntN(9) {
	case 0:
		x := float64(rng.IntN(1000))
		return validationEdit{"move " + layer, func(d *Document) *Document {
			if n := d.Find(layer); n != nil {
				n.Set("x", x)
			}
			return d
		}}
	case 1:
		id := nextID()
		return validationEdit{"add " + id + " to " + layer, func(d *Document) *Document {
			return add(d, layer, NewNode(id, "rectangle", map[string]any{"width": 4.0}))
		}}
	case 2:
		// An id another layer already uses.
		dup := map[string]string{"s1": "t1", "s2": "r2", "s3": "r3"}[other]
		return validationEdit{"add duplicate " + dup + " to " + layer, func(d *Document) *Document {
			return add(d, layer, NewNode(dup, "rectangle", nil))
		}}
	case 3:
		target := []string{"comp", "r2", "missing", "card"}[rng.IntN(4)]
		id := nextID()
		return validationEdit{"add ref to " + target + " in " + layer, func(d *Document) *Document {
			return add(d, layer, NewNode(id, "ref", map[string]any{"ref": target}))
		}}
	case 4:
		victim := []string{"r2", "r3", "card", "t1"}[rng.IntN(4)]
		return validationEdit{"remove " + victim, func(d *Document) *Document {
			if n := d.Find(victim); n != nil {
				n.Remove()
			}
			return d
		}}
	case 5:
		// Rename a node of another layer without a tracked operation, to an
		// id in use. Only validation can catch it, and it must: an untracked
		// change that passes is a bug checkIncremental reports.
		from := map[string]string{"s1": "t1", "s2": "r2", "s3": "r3"}[other]
		return validationEdit{"rename " + from + " to comp", func(d *Document) *Document {
			if n := d.Find(from); n != nil {
				n.ID = "comp"
			}
			return d
		}}
	case 6:
		// Make a frame a component, which an instance elsewhere may refer to.
		frame := map[string]string{"s1": "card", "s2": "r2", "s3": "r3"}[layer]
		return validationEdit{"make " + frame + " reusable", func(d *Document) *Document {
			if n := d.Find(frame); n != nil {
				n.Set("reusable", true)
			}
			return d
		}}
	case 7:
		// A component holding an instance of another, which may close a cycle.
		holder := map[string]string{"s1": "card", "s2": "r2", "s3": "r3"}[layer]
		target := map[string]string{"s1": "card", "s2": "r2", "s3": "r3"}[other]
		id := nextID()
		return validationEdit{"put " + target + " in " + holder, func(d *Document) *Document {
			return add(d, holder, NewNode(id, "ref", map[string]any{"ref": target}))
		}}
	default:
		id := nextID()
		return validationEdit{"add layer " + id, func(d *Document) *Document {
			d.AddChild(nil, NewNode(id, "frame", map[string]any{"width": 10.0}))
			return d
		}}
	}
}

// A layer that only moved names its own x and y, and nothing else.
func TestMovedOnly(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"a","type":"frame","x":0,"y":0,"width":300,"height":300,"children":[{"id":"inner","type":"rectangle","x":1,"y":2,"width":10,"height":10}]},
		{"id":"b","type":"rectangle","x":500,"y":0,"width":10,"height":10},
		{"id":"c","type":"frame","x":"$offset","y":0,"width":10,"height":10}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	for _, tc := range []struct {
		name  string
		layer string
		fn    func(d *Document)
		moved bool
	}{
		{"move a frame", "a", func(d *Document) { d.Find("a").Set("x", 40.5); d.Find("a").Set("y", -3.) }, true},
		{"move a layer without children", "b", func(d *Document) { d.Find("b").Set("y", 7.) }, true},
		{"move and resize", "a", func(d *Document) { d.Find("a").Set("x", 1.); d.Find("a").Set("width", 200.) }, false},
		{"move a child", "a", func(d *Document) { d.Find("inner").Set("x", 9.) }, false},
		{"move from a token", "c", func(d *Document) { d.Find("c").Set("x", 3.) }, false},
		{"move to a token", "b", func(d *Document) { d.Find("b").Set("x", "$offset") }, false},
		{"take a position away", "a", func(d *Document) { d.Find("a").Set("y", nil) }, false},
		{"rename", "a", func(d *Document) { d.Find("a").Set("name", "Screen") }, false},
	} {
		if err := w.EditSimple(tc.name, tc.fn); err != nil {
			t.Fatal(err)
		}
		if got := w.MovedOnly(d.Find(tc.layer)); got != tc.moved {
			t.Errorf("%s: moved only = %v, want %v", tc.name, got, tc.moved)
		}
	}
	// An edit that changes nothing announces no move.
	if err := w.EditSimple("nothing", func(*Document) {}); err != nil {
		t.Fatal(err)
	}
	if w.MovedOnly(d.Find("a")) || w.MovedOnly(d.Find("b")) {
		t.Error("an edit that changed nothing reported a move")
	}
}
