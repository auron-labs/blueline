package ble

import (
	"reflect"
	"strings"
	"testing"
)

// FuzzDecodeNode checks that text the fast decoder accepts is text
// encoding/json accepts, as the same layers.
func FuzzDecodeNode(f *testing.F) {
	for _, src := range []string{
		`{"type":"frame","id":"a","width":10,"children":[{"type":"text","id":"b","content":"hi"}]}`,
		`{"type":"frame","id":"a","x":1.50,"y":-0,"z":1e3,"w":01,"children":[]}`,
		`{"id":"a","type":"frame","children":null,"fill":[{"type":"color","color":"$x"},null,true]}`,
		`{"type":"text","id":"\u0061\n","content":"\ud83d\ude00 \ud83d é \/"}`,
		`{"type":"frame","type":"text","id":"a","fill":1,"fill":2}`,
		`{"Type":"frame","ID":"a","Children":[]}`,
		`{"type":1,"id":"a"}`,
		`{"type":"ref","id":"a","descendants":{"b/c":{"content":"x"}},"blueline":{"k":[]}}`,
		` { "type" : "frame" , "id" : "a" } x`,
		"{\"type\":\"text\",\"id\":\"a\",\"content\":\"\xff\t\"}",
		`{"type":"frame","id":"a","fill":{"a":1,"a":2}}`,
		`{"type":"frame","id":"a","children":[null]}`,
		`{"type":"frame","id":"a",}`,
		`null`,
	} {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		got, ok := newDecoder([]byte(src)).root()
		if !ok {
			return
		}
		cj := &nodeJSON{}
		if err := cj.UnmarshalJSON([]byte(src)); err != nil {
			t.Fatalf("decoded %q, which encoding/json rejects: %v", src, err)
		}
		want, err := nodeFromJSON(cj)
		if err != nil {
			t.Fatalf("decoded %q, which has no layer: %v", src, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q\ngot  %#v\nwant %#v", src, got, want)
		}
	})
}

// A layout holds instances that share properties with their component, and
// outlives edits of the document it was made from.
func TestEditingComponentLeavesOldLayoutAlone(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"type":"frame","id":"button","reusable":true,"width":40,"height":20,"children":[
			{"type":"rectangle","id":"bg","width":10,"height":10,"fill":"#ff0000"}]},
		{"type":"ref","id":"one","ref":"button","y":50}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fill := func(roots []*Expanded) any { return roots[1].Children[0].Node.Value("fill") }
	before := d.Layout(nil)
	d.Find("bg").Set("fill", "#00ff00")
	if got := fill(before.Roots); got != "#ff0000" {
		t.Fatalf("the old layout's instance is %v after the edit", got)
	}
	if got := fill(d.Layout(nil).Roots); got != "#00ff00" {
		t.Fatalf("the new layout's instance is %v", got)
	}
}
