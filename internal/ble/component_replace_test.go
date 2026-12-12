package ble

import (
	"strconv"
	"strings"
	"testing"
)

func repeatedCards(t *testing.T, second string) *Document {
	t.Helper()
	card := func(id string, y int, title, extra string) string {
		return `{"id":"` + id + `","type":"frame","name":"Card","x":0,"y":` + strconv.Itoa(y) + `,"width":200,"height":60,"layout":"vertical","fill":"#ffffff","children":[
			{"id":"` + id + `-title","type":"text","content":"` + title + `"` + extra + `},
			{"id":"` + id + `-mark","type":"rectangle","width":4,"height":4},
			{"id":"` + id + `-value","type":"text","content":"Value"}]}`
	}
	d, err := Parse(strings.NewReader(`{"version":"1","children":[{"id":"home","type":"frame","width":400,"height":400,"children":[`+
		card("a", 0, "First", `,"fontStyle":"italic"`)+","+card("b", 80, "Second", second)+`]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMakeComponentKeepsWhatDiffersBetweenTheCopies(t *testing.T) {
	d := repeatedCards(t, `,"fontStyle":"normal"`)
	found := d.RepeatedLayers()
	if len(found) != 1 || found[0].Count != 2 {
		t.Fatalf("repeated layers = %+v", found)
	}
	before, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	if err := w.MakeComponent([]string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	instance := d.Find("b")
	if instance.Type != "ref" || instance.RefID() != "a" || !d.Find("a").Reusable() {
		t.Fatalf("copy = %s %v", instance.Type, instance.RefID())
	}
	expanded := d.expandRef(instance)
	title := expanded.Children[0].Node
	if title.Str("content") != "Second" || title.Str("fontStyle") != "normal" {
		t.Errorf("title = %v %v", title.Value("content"), title.Value("fontStyle"))
	}
	if y, _ := Number(expanded.Node.Value("y")); y != 80 {
		t.Errorf("instance y = %v", expanded.Node.Value("y"))
	}
	if !w.Undo() {
		t.Fatal("nothing to undo")
	}
	if after, _ := w.Doc.Bytes(); string(after) != string(before) {
		t.Errorf("one undo did not restore the design:\n%s", after)
	}
}

// An override can change a property but not take it away, and metadata has no
// place on a layer inside an instance.
func TestMakeComponentRefusesWhatItCannotKeep(t *testing.T) {
	without := repeatedCards(t, "")
	if found := without.RepeatedLayers(); len(found) != 0 {
		t.Errorf("offered copies that differ by an absent property: %+v", found)
	}
	noted := repeatedCards(t, `,"fontStyle":"normal"`)
	noted.SetLayerMetadata("b-mark", "status", "draft", MetadataByPerson)
	if found := noted.RepeatedLayers(); len(found) != 0 {
		t.Errorf("offered a copy with metadata inside: %+v", found)
	}
	w := NewWorkspace(noted)
	if err := w.MakeComponent([]string{"a", "b"}); err == nil || noted.Find("a").Reusable() {
		t.Errorf("made a component anyway: %v", err)
	}
}
