package editor

import (
	"blueline/internal/ble"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The design's system has one spacing and one colour token, which a card
// repeated twice inside a screen holds as literals.
const issuesSystem = `{"version":"1","children":[],
	"variables":{"space.sm":{"type":"number","value":8},"text.muted":{"type":"color","value":"#666666"}},
	"blueline":{"schemaVersion":1,"designSystem":{"title":"Kit"}}}`

const issuesDesign = `{"version":"1","imports":{"kit":"kit.lib.ble"},
	"blueline":{"schemaVersion":1,"designSystemAlias":"kit"},
	"children":[{"id":"home","type":"frame","name":"Home","width":400,"height":400,"layout":"vertical","children":[
		{"id":"card-a","type":"frame","name":"Card","width":200,"height":60,"layout":"vertical","gap":8,"children":[
			{"id":"a-title","type":"text","content":"First","fill":"#666666"},
			{"id":"a-mark","type":"rectangle","width":4,"height":4},
			{"id":"a-value","type":"text","content":"Value","fill":"#111111"}]},
		{"id":"card-b","type":"frame","name":"Card","width":200,"height":60,"layout":"vertical","gap":8,"children":[
			{"id":"b-title","type":"text","content":"Second","fill":"#666666"},
			{"id":"b-mark","type":"rectangle","width":4,"height":4},
			{"id":"b-value","type":"text","content":"Value","fill":"#111111"}]}
	]}]}`

func issuesTester(t *testing.T) (*editorApp, func(label string)) {
	t.Helper()
	doc := parseIssuesDesign(t, issuesDesign)
	a := &editorApp{doc: &harnessDocument{}, cv: newCanvas(doc), inspectorTab: "Design"}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	return a, func(label string) {
		t.Helper()
		settle(tt)
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v in %v", label, err, tt.Texts())
		}
		settle(tt)
	}
}

func parseIssuesDesign(t *testing.T, data string) *ble.Document {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kit.lib.ble"), []byte(issuesSystem), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(data), dir)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func written(t *testing.T, doc *ble.Document) string {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBindingATokenRowIsOneStepThatLeavesOtherValues(t *testing.T) {
	a, click := issuesTester(t)
	before := written(t, a.cv.Doc)
	click("Bind 8 to space.sm, 2 frames · Gap")
	for _, id := range []string{"card-a", "card-b"} {
		if v := a.cv.Doc.Find(id).Value("gap"); v != "$kit:space.sm" {
			t.Errorf("%s gap = %v", id, v)
		}
	}
	if v := a.cv.Doc.Find("a-title").Value("fill"); v != "#666666" {
		t.Errorf("another row's value was bound: %v", v)
	}
	if !a.cv.WS.Undo() || written(t, a.cv.Doc) != before {
		t.Error("one undo did not restore the design")
	}
}

// Picking a layer from a row keeps the whole design listed, and its menu keeps
// that layer's value.
func TestKeepAsIsFromARowsLayer(t *testing.T) {
	a, click := issuesTester(t)
	click("#666666 to text.muted, 2 layers · Text colour")
	click("Select Home › First")
	click("Options for Home › First")
	click("Keep as is")
	var left []string
	for _, f := range a.cv.CheckFindings() {
		if f.Kind == ble.FindingLiteral && f.Property == "fill" {
			left = append(left, f.NodeID)
		}
	}
	if len(left) != 1 || left[0] != "b-title" {
		t.Errorf("text colour findings on %v", left)
	}
	if a.cv.Doc.Find("a-title").Value("fill") != "#666666" {
		t.Error("the value changed")
	}
}

func TestKeptValuesAreNotReportedOrBound(t *testing.T) {
	a, _ := issuesTester(t)
	literals := func() (found []ble.BindingFinding) {
		for _, f := range a.cv.CheckFindings() {
			if f.Kind == ble.FindingLiteral && f.NodeID == "a-title" {
				found = append(found, f)
			}
		}
		return found
	}
	if err := a.cv.WS.KeepValues(literals()...); err != nil {
		t.Fatal(err)
	}
	if got := literals(); len(got) != 0 {
		t.Fatalf("kept value still reported: %+v", got)
	}
	// The choice is part of the design, and binding everything respects it.
	reread := parseIssuesDesign(t, written(t, a.cv.Doc))
	ws := ble.NewWorkspace(reread)
	if _, err := ws.ConnectTokens(); err != nil {
		t.Fatal(err)
	}
	if v := reread.Find("a-title").Value("fill"); v != "#666666" {
		t.Errorf("kept value bound: %v", v)
	}
	if v := reread.Find("b-title").Value("fill"); v != "$kit:text.muted" {
		t.Errorf("b-title fill = %v", v)
	}
	// Another value in the same place is checked again.
	if err := a.cv.WS.EditSimple("Set fill", func(d *ble.Document) { d.Find("a-title").Set("fill", "#666666FF") }); err != nil {
		t.Fatal(err)
	}
	if len(literals()) != 1 {
		t.Error("a changed value stayed kept")
	}
	a.cv.WS.Undo()
	a.cv.WS.Undo()
	if len(literals()) != 1 {
		t.Error("undo did not report the value again")
	}
}

// Layers that share a value keep a row each, so binding one row changes only
// the layer it names.
func TestBindingARowOfSeveralSelectedLayersLeavesTheOthers(t *testing.T) {
	a, click := issuesTester(t)
	if err := a.cv.SelectByID([]string{"a-title", "b-title"}); err != nil {
		t.Fatal(err)
	}
	changed()
	click("Bind First Text colour to token")
	if v := a.cv.Doc.Find("a-title").Value("fill"); v != "$kit:text.muted" {
		t.Errorf("a-title fill = %v", v)
	}
	if v := a.cv.Doc.Find("b-title").Value("fill"); v != "#666666" {
		t.Errorf("b-title fill = %v", v)
	}
}
