package editor

import (
	"blueline/internal/ble"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const effectsFixture = `{"version":"1","variables":{"shade":{"type":"color","value":"#11223380"}},"children":[
 {"id":"card","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"#FFFFFF"},
 {"id":"base","type":"rectangle","reusable":true,"x":200,"y":0,"width":50,"height":50,"fill":"#FF0000","effect":{"type":"blur","radius":4}},
 {"id":"inst","type":"ref","ref":"base","x":300,"y":0}]}`

func effectsSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(effectsFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	return s
}

func effectJSON(t *testing.T, s *canvas, id string) string {
	t.Helper()
	b, err := json.Marshal(s.Doc.Find(id).Value("effect"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func inspectEffects(s *canvas, id string) *ui.Tester { //nolint:unparam // test helper kept general
	s.Sel = []string{id}
	a := &editorApp{cv: s}
	tt := newTester(func() {
		s.InvalidateLayout()
		ui.ScrollView().Style(style.Width(288), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
			a.addEffectButton(s.FindPath(id))
			a.effectSection(s.FindPath(id))
		})
	}, 288, 900)
	settle(tt)
	return tt
}

func TestEffectEditsAreOneUndoStepEach(t *testing.T) {
	s := effectsSession(t)
	tt := inspectEffects(s, "card")
	if got := effectJSON(t, s, "card"); got != `null` || s.WS.UndoDepth() != 0 {
		t.Fatalf("showing the section changed the document: %s, undo %d", got, s.WS.UndoDepth())
	}
	const shadow = `{"blur":8,"color":"#00000040","offset":{"x":0,"y":4},"shadowType":"outer","type":"shadow"}`
	const blur = `{"radius":8,"type":"background_blur"}`
	steps := []struct {
		do   func() error
		want string
	}{
		{func() error { return chooseAdd(tt, "Drop shadow") }, shadow},
		{func() error { return chooseAdd(tt, "Background blur") }, `[` + shadow + `,` + blur + `]`},
		{func() error { return tt.Click("Hide effect 1") }, `[{"blur":8,"color":"#00000040","enabled":false,"offset":{"x":0,"y":4},"shadowType":"outer","type":"shadow"},` + blur + `]`},
		{func() error { return tt.Click("Show effect 1") }, `[` + shadow + `,` + blur + `]`},
		{func() error { return tt.Click("Remove effect 1") }, `[` + blur + `]`},
		{func() error { return tt.Click("Remove effect 1") }, `null`},
	}
	for n, step := range steps {
		if err := step.do(); err != nil {
			t.Fatalf("step %d: %v", n, err)
		}
		settle(tt)
		if got := effectJSON(t, s, "card"); got != step.want {
			t.Errorf("step %d: %s, want %s", n, got, step.want)
		}
		if s.WS.UndoDepth() != n+1 {
			t.Errorf("step %d: undo depth %d, want %d", n, s.WS.UndoDepth(), n+1)
		}
	}
	for n := len(steps) - 2; n >= 0; n-- {
		s.WS.Undo()
		if got := effectJSON(t, s, "card"); got != steps[n].want {
			t.Errorf("undo to step %d: %s, want %s", n, got, steps[n].want)
		}
	}
	s.WS.Undo()
	if got := effectJSON(t, s, "card"); got != `null` {
		t.Errorf("fully undone: %s", got)
	}
}

func chooseAdd(tt *ui.Tester, label string) error {
	if err := tt.Click("Add effect"); err != nil {
		return fmt.Errorf("click add effect: %w", err)
	}
	if err := tt.Click(label); err != nil {
		return fmt.Errorf("click %s: %w", label, err)
	}
	return nil
}

func TestEffectFieldsEditTheChosenEffect(t *testing.T) {
	s := effectsSession(t)
	s.Doc.Find("card").Set("effect", []any{
		map[string]any{"type": "shadow", "shadowType": "outer", "offset": map[string]any{"x": 0.0, "y": 4.0}, "blur": 8.0, "color": "$shade"},
		map[string]any{"type": "blur", "radius": 6.0},
	})
	tt := inspectEffects(s, "card")
	if !tt.HasText("Drop shadow") || !tt.HasText("Layer blur") {
		t.Fatalf("effects not listed: %v", tt.Texts())
	}
	if !tt.HasText("$shade") {
		t.Errorf("the shadow colour binding is not shown: %v", tt.Texts())
	}

	// Select the blur and change its type: its amount carries over.
	if err := tt.Click("Select effect 2, Layer blur"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Effect type"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Background blur"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := effectJSON(t, s, "card"); !strings.Contains(got, `{"radius":6,"type":"background_blur"}`) {
		t.Errorf("after changing the type: %s", got)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth %d, want 1", s.WS.UndoDepth())
	}

	// Typing a radius, then stepping it, is one more undo step.
	typeInto(t, tt, "Effect radius", "12")
	tt.Key(0, ui.KeyUp)
	settle(tt)
	if got := effectJSON(t, s, "card"); !strings.Contains(got, `{"radius":13,"type":"background_blur"}`) {
		t.Errorf("after editing the radius: %s", got)
	}
	if s.WS.UndoDepth() != 2 {
		t.Errorf("undo depth %d, want 2 (consecutive edits of one field are one step)", s.WS.UndoDepth())
	}

	// Unlinking the bound shadow colour keeps its value.
	if err := tt.Click("Select effect 1, Drop shadow"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	chooseMenuItem(t, tt, "Bound Shadow color to $shade", "Detach")
	if got := effectJSON(t, s, "card"); !strings.Contains(got, `"color":"#11223380"`) {
		t.Errorf("after unlinking: %s", got)
	}
}

func TestInstanceEffectRemovalOverridesWithAnEmptyList(t *testing.T) {
	s := effectsSession(t)
	e := s.FindPath("inst")
	s.setEffect(e, "Remove effect", ble.RemoveEffect(e.Node.Value("effect"), 0))
	s.InvalidateLayout()
	if got := effectJSON(t, s, "inst"); got != `[]` {
		t.Errorf("instance effect = %s, want an empty override", got)
	}
	if got := effectJSON(t, s, "base"); got != `{"radius":4,"type":"blur"}` {
		t.Errorf("component changed: %s", got)
	}
	s.WS.Undo()
	if got := effectJSON(t, s, "inst"); got != `null` {
		t.Errorf("after undo: %s", got)
	}
}

func TestNoiseDensityIsEditedAsAPercentage(t *testing.T) {
	s := effectsSession(t)
	tt := inspectEffects(s, "card")
	if err := chooseAdd(tt, "Noise"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	typeInto(t, tt, "Effect density", "20")
	want := `{"color":"#00000040","density":0.2,"size":1,"type":"noise"}`
	if got := effectJSON(t, s, "card"); got != want {
		t.Errorf("noise = %s, want %s", got, want)
	}
}

// typeInto replaces the text of the number input with the given label.
func typeInto(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q field in %v", label, tt.Texts())
	}
	tt.ClickAt(pt(r.X+10, r.Y+r.H/2))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(text)
	settle(tt)
}

func TestShadowFieldsWriteOffsetAndBlur(t *testing.T) {
	s := effectsSession(t)
	s.Doc.Find("card").Set("effect", ble.NewEffect(ble.EffectDropShadow))
	tt := inspectEffects(s, "card")
	typeInto(t, tt, "Effect x", "7")
	typeInto(t, tt, "Effect blur", "20")
	want := `{"blur":20,"color":"#00000040","offset":{"x":7,"y":4},"shadowType":"outer","type":"shadow"}`
	if got := effectJSON(t, s, "card"); got != want {
		t.Errorf("shadow = %s, want %s", got, want)
	}
	if s.WS.UndoDepth() != 2 {
		t.Errorf("undo depth %d, want one step per field", s.WS.UndoDepth())
	}
	s.WS.Undo()
	s.WS.Undo()
	if got := effectJSON(t, s, "card"); got != `{"blur":8,"color":"#00000040","offset":{"x":0,"y":4},"shadowType":"outer","type":"shadow"}` {
		t.Errorf("undone = %s", got)
	}
}

func TestRemovingAnEffectBeforeTheFocusKeepsTheFocusedEffect(t *testing.T) {
	s := effectsSession(t)
	s.Doc.Find("card").Set("effect", []any{
		map[string]any{"type": "blur", "radius": 1.0},
		map[string]any{"type": "blur", "radius": 2.0},
		map[string]any{"type": "blur", "radius": 3.0},
		map[string]any{"type": "blur", "radius": 4.0},
	})
	s.effectFocus = listFocus{path: "card", index: 2}
	tt := inspectEffects(s, "card")
	if err := tt.Click("Remove effect 1"); err != nil {
		t.Fatal(err)
	}
	if s.effectFocus.index != 1 {
		t.Errorf("focus index %d, want 1 (still the third effect)", s.effectFocus.index)
	}
}
