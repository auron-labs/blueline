package ble

import (
	"strings"
	"testing"
)

const nestedInstanceDoc = `{"version":"1","children":[
 {"id":"button","type":"frame","reusable":true,"width":120,"height":40,"children":[
   {"id":"label","type":"text","content":"Button"}]},
 {"id":"card","type":"frame","reusable":true,"width":300,"height":200,"children":[
   {"id":"title","type":"text","content":"Title"},
   {"id":"action","type":"ref","ref":"button"}]},
 {"id":"screen","type":"frame","width":400,"height":300,"children":[
   {"id":"card-1","type":"ref","ref":"card"}]}]}`

func TestInstanceOverrides(t *testing.T) {
	d, err := Parse(strings.NewReader(nestedInstanceDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst := d.Find("card-1")

	list, err := d.InstanceDescendants(inst)
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(list))
	for _, item := range list {
		paths = append(paths, item.Path)
		if err := d.checkDescendantPath(inst, item.Path); err != nil {
			t.Errorf("listed path %q does not resolve: %v", item.Path, err)
		}
	}
	if got := strings.Join(paths, ","); got != "title,action,action/label" {
		t.Fatalf("descendant paths = %s", got)
	}

	if err := d.SetOverride(inst, "action/label", map[string]any{"content": "Continue"}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetOverride(inst, "action/label", map[string]any{"fontSize": 20.0}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetOverride(inst, "title", map[string]any{"content": "Welcome"}); err != nil {
		t.Fatal(err)
	}
	if got := inst.Override("action/label"); got["content"] != "Continue" || got["fontSize"] != 20.0 {
		t.Fatalf("overrides merge: %v", got)
	}
	roots := d.Layout(EstimateMeasurer{}).Roots
	card := roots[len(roots)-1].Children[0]
	if got := card.Children[0].Node.Str("content"); got != "Welcome" {
		t.Errorf("title content = %q", got)
	}
	if got := card.Children[1].Children[0].Node.Str("content"); got != "Continue" {
		t.Errorf("nested label content = %q", got)
	}

	for _, bad := range []struct {
		path  string
		props map[string]any
	}{
		{"missing", map[string]any{"content": "x"}},
		{"title", map[string]any{"type": "frame"}},
		{"title", map[string]any{}},
	} {
		if err := d.SetOverride(inst, bad.path, bad.props); err == nil {
			t.Errorf("SetOverride(%q, %v) succeeded", bad.path, bad.props)
		}
	}
	if err := d.SetOverride(d.Find("screen"), "title", map[string]any{"content": "x"}); err == nil {
		t.Error("override on a non-instance succeeded")
	}

	if !d.ClearOverride(inst, "action/label", "fontSize") || inst.Override("action/label")["content"] != "Continue" {
		t.Errorf("clearing one property: %v", inst.Override("action/label"))
	}
	if d.ClearOverride(inst, "action/label", "fontSize") {
		t.Error("clearing an absent property reported a change")
	}
	if !d.ClearOverride(inst, "action/label") || !d.ClearOverride(inst, "title") {
		t.Fatal("clearing whole overrides")
	}
	if inst.Has("descendants") {
		t.Errorf("empty descendants map left behind: %v", inst.Value("descendants"))
	}
}

func TestMoveNodeRejectsInvalidTargets(t *testing.T) {
	d, err := Parse(strings.NewReader(nestedInstanceDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	screen := d.Find("screen")
	if err := d.MoveNode(screen, d.Find("card-1"), 0); err == nil {
		t.Error("moved a node into an instance")
	}
	if err := d.MoveNode(d.Find("card"), d.Find("title"), 0); err == nil {
		t.Error("moved a node into its descendant")
	}
	if err := d.MoveNode(d.Find("title"), d.Find("screen"), 99); err != nil {
		t.Fatal(err)
	}
	if got := d.Find("title").Index(); got != 1 {
		t.Errorf("index clamped to %d, want 1", got)
	}
}

func TestReplaceDescendant(t *testing.T) {
	d, err := Parse(strings.NewReader(nestedInstanceDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst := d.Find("card-1")
	plain := &Node{ID: "x", Type: "text", props: map[string]any{"content": "Swapped", "x": 5.0}}
	if err := d.ReplaceDescendant(inst, "title", plain); err != nil {
		t.Fatal(err)
	}
	if err := d.ReplaceDescendant(inst, "action", d.Find("button")); err != nil {
		t.Fatal(err)
	}
	if spec := inst.Override("title"); spec["type"] != "text" || spec["id"] != "title" || spec["x"] != nil {
		t.Fatalf("plain replacement spec = %v", spec)
	}
	if spec := inst.Override("action"); spec["type"] != "ref" || spec["ref"] != "button" {
		t.Fatalf("component replacement spec = %v", spec)
	}
	roots := d.Layout(EstimateMeasurer{}).Roots
	card := roots[len(roots)-1].Children[0]
	if got := card.Children[0].Node.Str("content"); got != "Swapped" {
		t.Errorf("replaced title content = %q", got)
	}
	if err := d.ReplaceDescendant(inst, "missing", plain); err == nil {
		t.Error("replacing a missing descendant should fail")
	}
}
