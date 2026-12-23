package editor

import (
	"blueline/internal/ble"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

const textHotkeyDoc = `{"version":"1","variables":{"size":{"type":"number","value":20}},"children":[
 {"type":"frame","id":"one","x":0,"y":0,"width":600,"height":400,"layout":"none","children":[
  {"type":"text","id":"a","x":10,"y":10,"content":"A","fontSize":16,"fontWeight":400},
  {"type":"text","id":"b","x":10,"y":60,"content":"B","fontSize":30,"fontWeight":700,"fontStyle":"italic"},
  {"type":"text","id":"bound","x":10,"y":110,"content":"C","fontSize":"$size"},
  {"type":"text","id":"bare","x":10,"y":160,"content":"D"},
  {"type":"rectangle","id":"box","x":200,"y":10,"width":40,"height":40}]},
 {"type":"frame","id":"card","reusable":true,"x":0,"y":500,"children":[{"type":"text","id":"label","content":"L","fontSize":14}]},
 {"type":"ref","id":"inst","ref":"card","x":300,"y":500}]}`

func textHotkeySession(t *testing.T, paths ...string) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(textHotkeyDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.Sel = paths
	return s
}

func press(cv *canvas, mods ui.Modifiers, key ui.Key) bool {
	return cv.key(ui.InputEvent{Mods: mods, Key: key})
}

func TestTextHotkeysAdjustEverySelectedTextLayerInOneUndoStep(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mods     ui.Modifiers
		key      ui.Key
		property string
		a, b     float64
	}{
		{"size up", ui.Cmd | ui.Shift, ui.KeyPeriod, "fontSize", 17, 31},
		{"size down", ui.Cmd | ui.Shift, ui.KeyComma, "fontSize", 15, 29},
		{"weight up", ui.Cmd | ui.Alt, ui.KeyPeriod, "fontWeight", 500, 800},
		{"weight down", ui.Cmd | ui.Alt, ui.KeyComma, "fontWeight", 300, 600},
		{"letter spacing up", ui.Alt, ui.KeyPeriod, "letterSpacing", 0.1, 0.1},
		{"letter spacing down", ui.Alt, ui.KeyComma, "letterSpacing", -0.1, -0.1},
		{"line height up", ui.Alt | ui.Shift, ui.KeyPeriod, "lineHeight", 1.3, 1.3},
		{"line height down", ui.Alt | ui.Shift, ui.KeyComma, "lineHeight", 1.1, 1.1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := textHotkeySession(t, "one/a", "one/b")
			depth := s.WS.UndoDepth()
			if !press(s, tc.mods, tc.key) {
				t.Fatal("key was not handled")
			}
			if got := multiNum(t, s, "a", tc.property); got != tc.a {
				t.Errorf("a %s = %v, want %v", tc.property, got, tc.a)
			}
			if got := multiNum(t, s, "b", tc.property); got != tc.b {
				t.Errorf("b %s = %v, want %v", tc.property, got, tc.b)
			}
			if got := s.WS.UndoDepth(); got != depth+1 {
				t.Errorf("undo depth = %d, want %d", got, depth+1)
			}
			s.WS.Undo()
			if got := multiNum(t, s, "a", tc.property); got == tc.a {
				t.Errorf("undo left a %s at %v", tc.property, got)
			}
		})
	}
}

func TestTextHotkeysClampValues(t *testing.T) {
	s := textHotkeySession(t, "one/a")
	s.Doc.Find("a").Set("fontSize", 1.0)
	s.Doc.Find("a").Set("fontWeight", 900.0)
	s.InvalidateLayout()
	press(s, ui.Cmd|ui.Shift, ui.KeyComma)
	press(s, ui.Cmd|ui.Alt, ui.KeyPeriod)
	if got := multiNum(t, s, "a", "fontSize"); got != 1 {
		t.Errorf("font size = %v, want it held at 1", got)
	}
	if got := multiNum(t, s, "a", "fontWeight"); got != 900 {
		t.Errorf("font weight = %v, want it held at 900", got)
	}
}

func TestBoldAndItalicToggleAcrossTheSelection(t *testing.T) {
	s := textHotkeySession(t, "one/a", "one/b")
	press(s, ui.Cmd, ui.KeyB)
	if multiNum(t, s, "a", "fontWeight") != 700 || multiNum(t, s, "b", "fontWeight") != 700 {
		t.Fatal("mixed selection should become bold")
	}
	press(s, ui.Cmd, ui.KeyB)
	if multiNum(t, s, "a", "fontWeight") != 400 || multiNum(t, s, "b", "fontWeight") != 400 {
		t.Fatal("all-bold selection should return to regular")
	}
	press(s, ui.Cmd, ui.KeyI)
	if got := s.Doc.Find("a").Value("fontStyle"); got != "italic" {
		t.Fatalf("a fontStyle = %v, want italic", got)
	}
	press(s, ui.Cmd, ui.KeyI)
	if got := s.Doc.Find("b").Value("fontStyle"); got != "normal" {
		t.Fatalf("b fontStyle = %v, want normal", got)
	}
}

func TestTextCommandsRunFromAMenu(t *testing.T) {
	s := textHotkeySession(t, "one/a")
	if !s.editCommand("bold") || multiNum(t, s, "a", "fontWeight") != 700 {
		t.Fatal("Bold from a menu did not bolden the text")
	}
	s.Sel = []string{"one/box"}
	if s.editCommand("bold") {
		t.Fatal("Bold reported a change with no text selected")
	}
}

func TestTextHotkeysLeaveTokenBoundValuesAlone(t *testing.T) {
	s := textHotkeySession(t, "one/a", "one/bound")
	press(s, ui.Cmd|ui.Shift, ui.KeyPeriod)
	if got := s.Doc.Find("bound").Value("fontSize"); got != "$size" {
		t.Errorf("bound size = %v, want it untouched", got)
	}
	if got := multiNum(t, s, "a", "fontSize"); got != 17 {
		t.Errorf("unbound layer size = %v, want 17", got)
	}
	if s.Status == "" {
		t.Error("no hint shown for the bound layer")
	}
}

func TestTextHotkeysWriteInstanceOverrides(t *testing.T) {
	s := textHotkeySession(t, "inst/label")
	press(s, ui.Cmd|ui.Shift, ui.KeyPeriod)
	desc, _ := s.Doc.Find("inst").Value("descendants").(map[string]any)
	spec, _ := desc["label"].(map[string]any)
	if spec["fontSize"] != 15.0 {
		t.Fatalf("override = %v, want fontSize 15", desc)
	}
	if got := multiNum(t, s, "label", "fontSize"); got != 14 {
		t.Fatalf("component fontSize = %v, want it unchanged", got)
	}
}

func TestTextHotkeysIgnoreNonTextAndTextEditing(t *testing.T) {
	s := textHotkeySession(t, "one/box")
	if press(s, ui.Cmd, ui.KeyB) {
		t.Error("a rectangle should not consume the key")
	}
	s.Sel = []string{"one/a"}
	s.textEdit.path = "one/a"
	depth := s.WS.UndoDepth()
	press(s, ui.Cmd|ui.Shift, ui.KeyPeriod)
	press(s, ui.Cmd, ui.KeyB)
	if s.WS.UndoDepth() != depth || multiNum(t, s, "a", "fontSize") != 16 {
		t.Error("keys changed the layer while its text was being edited")
	}
}
