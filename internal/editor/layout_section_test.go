package editor

import (
	"blueline/internal/ble"
	"encoding/json"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func layoutTester(t *testing.T, frame string, setPrefs ...func(*prefs)) (*canvas, *ui.Tester) {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[`+frame+`]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	for _, set := range setPrefs {
		set(s.sh.prefs)
	}
	s.Sel = []string{"f"}
	a := &editorApp{cv: s}
	tt := newTester(func() { a.inspector() }, 384, 1600)
	return s, tt
}

func frameProps(t *testing.T, s *canvas, keys ...string) string {
	t.Helper()
	values := make([]any, len(keys))
	for i, key := range keys {
		values[i] = s.Doc.Find("f").Value(key)
	}
	b, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAlignmentGridPlacesChildrenAlongTheLayout(t *testing.T) {
	for _, tc := range []struct {
		name, layout, justify, click, want string
	}{
		{"row", "horizontal", "start", "Place children bottom center", `["center","end"]`},
		{"column", "vertical", "start", "Place children bottom center", `["end","center"]`},
		{"spread stays spread", "horizontal", "space_between", "Place children bottom center", `["space_between","end"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tt := layoutTester(t, `{"id":"f","type":"frame","width":200,"height":100,"layout":"`+tc.layout+`","justifyContent":"`+tc.justify+`"}`)
			if err := tt.Click(tc.click); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if got := frameProps(t, s, "justifyContent", "alignItems"); got != tc.want || s.WS.UndoDepth() != 1 {
				t.Fatalf("justify and align = %s, undo %d, want %s in one step", got, s.WS.UndoDepth(), tc.want)
			}
		})
	}
}

func TestPaddingSidesModeSplitsAndJoinsPadding(t *testing.T) {
	s, tt := layoutTester(t, `{"id":"f","type":"frame","width":200,"height":100,"padding":8}`)
	choose := func(mode string) {
		t.Helper()
		if err := tt.Click("Padding sides"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(mode); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	choose("Sides")
	if got := frameProps(t, s, "padding"); got != `[[8,8,8,8]]` {
		t.Fatalf("per side padding = %s", got)
	}
	choose("All")
	if got := frameProps(t, s, "padding"); got != `[8]` {
		t.Fatalf("one padding = %s", got)
	}
}

func TestStrokeIsAddedHiddenAndRemovedFromItsSection(t *testing.T) {
	s, tt := layoutTester(t, `{"id":"f","type":"frame","width":200,"height":100}`)
	for _, step := range []struct{ click, want string }{
		{"Add stroke", `["#000000",1]`},
		{"Hide stroke", `[{"color":"#000000","enabled":false,"type":"color"},1]`},
		{"Remove stroke", `[null,1]`},
	} {
		if err := tt.Click(step.click); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if got := frameProps(t, s, "stroke", "strokeWidth"); got != step.want {
			t.Fatalf("after %q: %s, want %s", step.click, got, step.want)
		}
	}
	if s.WS.UndoDepth() != 3 {
		t.Errorf("undo depth %d, want a step each", s.WS.UndoDepth())
	}
}

func TestSizeFieldKeepsTheFocusWhileAHuggingFrameBecomesFixed(t *testing.T) {
	s, tt := layoutTester(t, `{"id":"f","type":"frame","x":0,"y":0,"children":[{"id":"c","type":"rectangle","width":40,"height":20}]}`)
	if err := tt.Click("W"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	for _, r := range "120" {
		tt.Type(string(r))
		settle(tt)
	}
	if got := frameProps(t, s, "width"); got != `[120]` {
		t.Fatalf("width = %s, want what was typed", got)
	}
}

func TestNarrowPanelFieldsTakeAPressOnTheirValue(t *testing.T) {
	for _, field := range []string{"W", "H", "Gap", "Padding"} {
		_, tt := layoutTester(t, `{"id":"f","type":"frame","width":300,"height":300}`, func(p *prefs) { p.InspectorWidth = inspectorSize.min })
		if err := tt.Click(field); err != nil {
			t.Fatal(err)
		}
		if !tt.Focused(field) {
			t.Errorf("a press on %s did not focus it", field)
		}
	}
}

func TestPaintChoicesDoNotReturnWithTheSelection(t *testing.T) {
	s, tt := layoutTester(t, `{"id":"f","type":"frame","width":200,"height":100,"fill":"#FF0000"},{"id":"g","type":"frame","width":20,"height":20}`)
	if err := tt.Click("Select fill 1, #FF0000"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"g", "f"} {
		s.Sel = []string{id}
		settle(tt)
	}
	if _, open := tt.Find("Blend mode"); open {
		t.Error("the fill's choices opened again")
	}
}

func TestSizingFollowsWhatLayoutReads(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1",
 "variables":{"size.hug":{"type":"string","value":"fit_content"}},
 "children":[
  {"type":"frame","id":"bound","x":0,"y":0,"width":"$size.hug","height":40},
  {"type":"rectangle","id":"odd","x":0,"y":0,"width":"fitness","height":40}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	if got := s.sizingMode(s.FindPath("bound"), "width"); got != sizeHug {
		t.Errorf("width bound to fit_content = %s, want %s", got, sizeHug)
	}
	if got := s.sizingMode(s.FindPath("odd"), "width"); got != sizeFixed {
		t.Errorf("width %q = %s, want %s", "fitness", got, sizeFixed)
	}
}
