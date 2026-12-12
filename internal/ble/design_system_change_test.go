package ble_test

import (
	"blueline/internal/ble"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// changeFixture is a saved design on the system "old", with dark and light
// screens, a component standing in both, and the system "new", which has only
// $ink and the component "chip" by name.
func changeFixture(t *testing.T) (w *ble.Workspace, next string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("old.lib.ble", `{"version":"1","blueline":{"schemaVersion":1,"designSystem":{"title":"Old"}},
	 "themes":{"mode":["Dark","Light"]},
	 "variables":{
	  "ink":{"type":"color","value":"#111111"},
	  "surface":{"type":"color","value":[{"value":"#000000","theme":{"mode":"Dark"}},{"value":"#ffffff","theme":{"mode":"Light"}}]},
	  "gap":{"type":"number","value":[{"value":4,"theme":{"mode":"Dark"}},{"value":8,"theme":{"mode":"Light"}}]}},
	 "children":[
	  {"id":"chip","type":"frame","reusable":true,"fill":"$surface","children":[]},
	  {"id":"tag","type":"frame","reusable":true,"fill":"$surface","children":[]}]}`)
	next = write("new.lib.ble", `{"version":"1","blueline":{"schemaVersion":1,"designSystem":{"title":"New"}},
	 "variables":{"ink":{"type":"color","value":"#222222"},"space":{"type":"number","value":12}},
	 "children":[{"id":"chip","type":"frame","reusable":true,"fill":"$ink","children":[]}]}`)
	design := `{"version":"1","imports":{"old":"old.lib.ble"},
	 "blueline":{"schemaVersion":1,"designSystemAlias":"old"},
	 "variables":{"card":{"type":"color","value":"$old:surface"}},
	 "children":[
	  {"id":"card-master","type":"frame","reusable":true,"layout":"vertical","fill":"$old:surface","width":100,"height":100,"children":[
	    {"id":"label","type":"text","content":"Hi","fill":"$old:ink","stroke":"$card"}]},
	  {"id":"dark","type":"frame","layout":"vertical","gap":"$old:gap","fill":"$old:surface","children":[
	    {"id":"dark-card","type":"ref","ref":"card-master"},
	    {"id":"dark-chip","type":"ref","ref":"old:chip"},
	    {"id":"dark-tag","type":"ref","ref":"old:tag"}]},
	  {"id":"light","type":"frame","theme":{"mode":"Light"},"layout":"vertical","gap":"$old:gap","fill":"$old:surface","padding":["$old:gap",2],"children":[
	    {"id":"light-card","type":"ref","ref":"card-master","descendants":{"label":{"stroke":"$old:surface"}}},
	    {"id":"light-note","type":"rectangle","width":10,"height":10,"fill":"$card"}]}]}`
	doc, err := ble.Parse(strings.NewReader(design), dir)
	if err != nil {
		t.Fatal(err)
	}
	return ble.NewWorkspace(doc), next
}

// looks is every paint and spacing value each layer shows, by path.
func looks(t *testing.T, d *ble.Document) map[string]string {
	t.Helper()
	out := map[string]string{}
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		for _, property := range []string{"fill", "stroke", "gap", "padding"} {
			value, ok := e.Node.Get(property)
			if !ok {
				continue
			}
			list, isList := value.([]any)
			if !isList {
				list = []any{value}
			}
			shown := make([]any, len(list))
			for i, item := range list {
				resolved, err := d.Eval(item, d.ThemeAt(e))
				if err != nil {
					t.Fatalf("%s.%s: %v", e.Path(), property, err)
				}
				shown[i] = resolved
			}
			raw, err := json.Marshal(shown)
			if err != nil {
				t.Fatal(err)
			}
			out[e.Path()+"."+property] = string(raw)
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, root := range d.Layout(nil).Roots {
		walk(root)
	}
	return out
}

func documentBytes(t *testing.T, d *ble.Document) []byte {
	t.Helper()
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDetachDesignSystemKeepsEveryLookInOneStep(t *testing.T) {
	for _, linked := range []bool{false, true} {
		t.Run(fmt.Sprintf("linked components %t", linked), func(t *testing.T) {
			w, _ := changeFixture(t)
			if !linked {
				w.Doc.FindLocal("dark").Children()[1].Remove()
				w.Doc.FindLocal("dark").Children()[1].Remove()
			}
			before, shown := documentBytes(t, w.Doc), looks(t, w.Doc)

			change, err := w.ChangeDesignSystem("")
			if err != nil {
				t.Fatal(err)
			}
			// Seven in layers, one in an override and one in a variable.
			want := ble.SystemChange{Bound: 9, Plain: 9}
			if linked {
				want.Linked = 2
			}
			if change != want {
				t.Fatalf("change = %+v, want %+v", change, want)
			}
			// Components still linked to the system resolve through its import.
			if w.Doc.Blueline.DesignSystemAlias != "" || (w.Doc.Imports["old"] != "") != linked {
				t.Fatalf("alias %q, imports %v", w.Doc.Blueline.DesignSystemAlias, w.Doc.Imports)
			}
			if data := documentBytes(t, w.Doc); bytes.Contains(data, []byte("$old:")) {
				t.Fatalf("bindings left behind:\n%s", data)
			}
			after := looks(t, w.Doc)
			for key, want := range shown {
				if after[key] != want {
					t.Errorf("%s shows %s, want %s", key, after[key], want)
				}
			}
			// The design's own variable still follows each mode.
			for mode, want := range map[string]string{"Dark": "#000000", "Light": "#ffffff"} {
				if got, err := w.Doc.Eval("$card", ble.Theme{"mode": mode}); err != nil || got != want {
					t.Errorf("$card in %s = %v, %v; want %s", mode, got, err, want)
				}
			}
			w.Undo()
			if got := documentBytes(t, w.Doc); !bytes.Equal(got, before) || w.UndoLabel() != "" {
				t.Fatalf("one undo should restore the design:\n%s", got)
			}
		})
	}
}

// A script is converted when it could not draw the same without the system,
// whether it names a token or a component.
func TestDetachDesignSystemKeepsScriptOutput(t *testing.T) {
	w, _ := changeFixture(t)
	// With no other instance linked, the import goes unless a script needs it.
	for _, id := range []string{"dark-chip", "dark-tag"} {
		w.Doc.FindLocal(id).Remove()
	}
	for file, child := range map[string]string{
		"dot.ts":  `{ type: "rectangle", width: 10, height: 10, fill: token("ink") }`,
		"chip.ts": `{ type: "ref", ref: component("chip") }`,
	} {
		script := `import { defineScript, token, component } from "blueline";
export default defineScript({ generate() { return { children: [` + child + `] }; } });`
		if err := os.WriteFile(filepath.Join(w.Doc.Dir(), file), []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		w.Doc.AddChild(nil, ble.NewNode(file, "script", map[string]any{
			"scriptUri": file, "width": 10., "height": 10., "theme": map[string]any{"mode": "Light"}, "fill": "$old:surface",
		}))
	}

	change, err := w.ChangeDesignSystem("")
	if err != nil {
		t.Fatal(err)
	}
	dot, chip := w.Doc.FindLocal("dot.ts"), w.Doc.FindLocal("chip.ts")
	if change.Scripts != 2 || dot.Type != "group" || chip.Type != "group" {
		t.Fatalf("change %+v, layers %s and %s", change, dot.Type, chip.Type)
	}
	if got := dot.Children()[0].Str("fill"); got != "#111111" {
		t.Errorf("converted fill = %q", got)
	}
	// The group draws what the script layer drew around its output.
	if got := dot.Str("fill"); got != "#ffffff" {
		t.Errorf("group fill = %q", got)
	}
	// The component the script placed still resolves.
	if w.Doc.Imports["old"] == "" || w.Doc.Find(chip.Children()[0].RefID()) == nil {
		t.Errorf("imports %v", w.Doc.Imports)
	}
}

// Overrides are keyed by layer id, which override content need not keep unique
// and may be spelled short.
func TestDetachDesignSystemWithAwkwardOverrideKeys(t *testing.T) {
	_, next := changeFixture(t)
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","imports":{"old":"old.lib.ble"},
	 "blueline":{"schemaVersion":1,"designSystemAlias":"old"},
	 "children":[
	  {"id":"card","type":"frame","reusable":true,"children":[
	    {"id":"wrap","type":"frame","theme":{"mode":"Light"},"children":[{"id":"deep","type":"rectangle","fill":"$old:ink"}]},
	    {"id":"slot","type":"frame"}]},
	  {"id":"short","type":"ref","ref":"card","descendants":{"deep":{"fill":"$old:surface"}}},
	  {"id":"twins","type":"ref","ref":"card","descendants":{"slot":{"children":[
	    {"id":"twin","type":"rectangle","fill":"#123456"},
	    {"id":"twin","type":"rectangle","fill":"$old:ink"}]}}}]}`), filepath.Dir(next))
	if err != nil {
		t.Fatal(err)
	}
	w := ble.NewWorkspace(doc)
	shown := looks(t, w.Doc)
	if _, err := w.ChangeDesignSystem(""); err != nil {
		t.Fatal(err)
	}
	for key, want := range looks(t, w.Doc) {
		if shown[key] != want {
			t.Errorf("%s shows %s, was %s", key, want, shown[key])
		}
	}
}

func TestSwitchDesignSystemMovesByNameAndKeepsTheRest(t *testing.T) {
	w, next := changeFixture(t)
	before, shown := documentBytes(t, w.Doc), looks(t, w.Doc)

	system, err := ble.ReadDesignSystem(next)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := w.PlanDesignSystem(system, next)
	if err != nil {
		t.Fatal(err)
	}
	if got := documentBytes(t, w.Doc); !bytes.Equal(got, before) || w.UndoLabel() != "" {
		t.Fatal("planning changed the design")
	}
	change, err := w.ChangeDesignSystem(next)
	if err != nil {
		t.Fatal(err)
	}
	want := ble.SystemChange{Bound: 9, Moved: 1, Plain: 8, Linked: 1}
	if plan != want || change != want {
		t.Fatalf("plan = %+v, change = %+v, want %+v", plan, change, want)
	}
	if got := w.Doc.FindLocal("label").Str("fill"); got != "$new:ink" {
		t.Errorf("matched binding = %q", got)
	}
	after := looks(t, w.Doc)
	for key, was := range shown {
		// The matched token and component take the new system's values.
		if strings.HasSuffix(key, "label.fill") || key == "dark/dark-chip.fill" {
			was = `["#222222"]`
		}
		if after[key] != was {
			t.Errorf("%s shows %s, want %s", key, after[key], was)
		}
	}
	if w.Doc.Imports["old"] == "" {
		t.Error("the unmatched component lost its import")
	}
	w.Undo()
	if got := documentBytes(t, w.Doc); !bytes.Equal(got, before) || w.UndoLabel() != "" {
		t.Fatalf("one undo should restore the design:\n%s", got)
	}
}

func TestAttachDesignSystemBindsMatchingValuesInOneStep(t *testing.T) {
	_, next := changeFixture(t)
	doc := ble.NewDocument()
	doc.SetDir(filepath.Dir(next))
	doc.AddChild(nil, ble.NewNode("box", "rectangle", map[string]any{"fill": "#222222", "stroke": "#333333"}))
	w := ble.NewWorkspace(doc)

	change, err := w.ChangeDesignSystem(next)
	if err != nil {
		t.Fatal(err)
	}
	box := w.Doc.FindLocal("box")
	if change.Attached != 1 || box.Str("fill") != "$new:ink" || box.Str("stroke") != "#333333" {
		t.Fatalf("change %+v, fill %q, stroke %q", change, box.Str("fill"), box.Str("stroke"))
	}
	w.Undo()
	if got := w.Doc.FindLocal("box").Str("fill"); got != "#222222" || len(w.Doc.Imports) != 0 {
		t.Fatalf("undo left fill %q and imports %v", got, w.Doc.Imports)
	}
}
