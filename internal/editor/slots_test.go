package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

const slotDoc = `{"version":"2.22","children":[
 {"type":"frame","id":"card","reusable":true,"width":200,"height":200,"layout":"vertical","children":[
  {"type":"frame","id":"body","width":"fill_container","height":100},
  {"type":"frame","id":"filled","width":"fill_container","height":40,"children":[{"type":"rectangle","id":"r","width":10,"height":10}]}]},
 {"type":"frame","id":"button","reusable":true,"width":80,"height":30},
 {"type":"frame","id":"plain","width":50,"height":50},
 {"type":"ref","ref":"card","id":"inst","x":300,"y":0}]}`

func slotSession(t *testing.T) *session {
	t.Helper()
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	doc, err := pen.Parse(strings.NewReader(slotDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s
}

func TestMakeSlotEligibility(t *testing.T) {
	s := slotSession(t)
	for path, want := range map[string]bool{
		"card/body":   true,  // empty frame inside a component origin
		"card/filled": false, // has children
		"card":        false, // the origin itself
		"plain":       false, // not in a component
		"inst/body":   false, // inside an instance
	} {
		if got := s.canMakeSlot(s.byPath[path]); got != want {
			t.Errorf("canMakeSlot(%s) = %v, want %v", path, got, want)
		}
	}

	s.sel = []string{"card/body"}
	s.makeSlot()
	if _, ok := s.byPath["card/body"].Node.Slot(); !ok {
		t.Fatal("body is not a slot after Make slot")
	}
	if s.canMakeSlot(s.byPath["card/body"]) {
		t.Error("a slot offers Make slot again")
	}
	s.ws.Undo()
	s.refresh()
	if _, ok := s.byPath["card/body"].Node.Slot(); ok {
		t.Error("Make slot took more than one undo step or did not undo")
	}
}

func TestSlotSuggestionsRoundTripThroughFile(t *testing.T) {
	s := slotSession(t)
	s.sel = []string{"card/body"}
	s.makeSlot()
	body := s.byPath["card/body"]
	s.toggleSlotSuggestion(body, "button")
	s.toggleSlotSuggestion(s.byPath["card/body"], "brand:chip")

	data, err := s.doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := pen.Parse(strings.NewReader(string(data)), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	reloaded.EachNode(func(n *pen.Node) bool {
		if n.ID == "body" {
			got, _ = n.Slot()
		}
		return true
	})
	if strings.Join(got, ",") != "button,brand:chip" {
		t.Fatalf("suggestions after reload = %v", got)
	}

	s.toggleSlotSuggestion(s.byPath["card/body"], "button")
	if ids, _ := s.byPath["card/body"].Node.Slot(); strings.Join(ids, ",") != "brand:chip" {
		t.Fatalf("suggestions after removal = %v", ids)
	}
	s.sel = []string{"card/body"}
	s.removeSlot()
	if _, ok := s.byPath["card/body"].Node.Slot(); ok {
		t.Fatal("slot status remains after Remove slot")
	}
}

func TestInsertSuggestionIntoInstanceSlot(t *testing.T) {
	s := slotSession(t)
	s.sel = []string{"card/body"}
	s.makeSlot()
	s.toggleSlotSuggestion(s.byPath["card/body"], "button")

	slot := s.byPath["inst/body"]
	if ids, ok := slotSuggestions(slot); !ok || len(ids) != 1 || ids[0] != "button" {
		t.Fatalf("instance slot suggestions = %v, %v", ids, ok)
	}
	s.sel = []string{"inst/body"}
	s.insertIntoSlot("button")

	inst, _ := s.refOwner(s.byPath["inst"])
	desc, _ := inst.Props["descendants"].(map[string]any)
	spec, _ := desc["body"].(map[string]any)
	kids, _ := spec["children"].([]any)
	if len(kids) != 1 || kids[0].(map[string]any)["ref"] != "button" {
		t.Fatalf("override children = %v", spec)
	}
	// the origin keeps its slot empty; the content belongs to the instance
	if len(s.byPath["card/body"].Children) != 0 {
		t.Error("origin slot gained content")
	}
	if len(s.byPath["inst/body"].Children) != 1 {
		t.Error("instance slot is not populated")
	}
	s.ws.Undo()
	s.refresh()
	if len(s.byPath["inst/body"].Children) != 0 {
		t.Error("insert took more than one undo step")
	}
}

func TestDesignSystemContextListsSlotSuggestions(t *testing.T) {
	d := parseFixture(t, "romlin.pen")
	card := d.Library("romlin").Components()[0]
	card.Set("slot", []any{"button-primary"})
	got := d.DesignSystemContext().Components["romlin:"+card.ID].Slots[card.ID]
	if len(got) != 1 || got[0] != "romlin:button-primary" {
		t.Fatalf("slot suggestions = %v", got)
	}
}

func TestSlotMarkingIsNotExported(t *testing.T) {
	export := func(s *session) []byte {
		path := filepath.Join(t.TempDir(), "out.png")
		if err := s.ExportImage(path, 1); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	s := slotSession(t)
	before := export(s)
	s.sel = []string{"card/body"}
	s.makeSlot()
	s.sel = nil
	if !bytes.Equal(before, export(s)) {
		t.Fatal("making a slot changed the exported image")
	}
}

func TestAgentCreatesAndFillsSlots(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecuteOne(`
		const card = doc.create("frame", {reusable: true, width: 200, height: 200});
		const body = doc.create("frame", {width: 100, height: 50}, card);
		const button = doc.create("frame", {reusable: true, width: 80, height: 30});
		doc.set(body, "slot", [button]);
		const inst = doc.create("ref", {ref: card, x: 400, y: 0});
		return {card, body, button, inst};`)
	f.s.refresh()
	card, body, button := ids["card"], ids["body"], ids["button"]
	if got, ok := slotSuggestions(f.s.byPath[card+"/"+body]); !ok || len(got) != 1 || got[0] != button {
		t.Fatalf("slot created by execute = %v, %v", got, ok)
	}
	f.editsOne(`doc.set("` + body + `", "slot", false)`)
	f.s.refresh()
	if _, ok := slotSuggestions(f.s.byPath[card+"/"+body]); ok {
		t.Fatal("slot: false left the frame a slot")
	}
}

func (f *inspectFixture) mustExecuteOne(js string) map[string]string {
	f.t.Helper()
	before := f.s.ws.UndoDepth()
	raw, _ := f.mustExecute(js).(map[string]any)
	if got := f.s.ws.UndoDepth() - before; got != 1 {
		f.t.Fatalf("added %d undo steps, want 1", got)
	}
	out := map[string]string{}
	for k, v := range raw {
		out[k], _ = v.(string)
	}
	return out
}
