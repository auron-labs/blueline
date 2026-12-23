//go:build harness

package editor

import (
	"blueline/internal/ble"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

// Pressing a command's own default key runs that command, not another whose
// key matches first.
func TestEachDefaultKeyRunsItsCommand(t *testing.T) {
	prefs := loadPrefs("")
	for i := range commands {
		c := &commands[i]
		if c.run == nil && c.try == nil || c.global {
			continue
		}
		for _, k := range prefs.shortcuts(c) {
			if got := prefs.keyCommand(ui.InputEvent{Key: k.key, Mods: k.mods}); got != c {
				ran := "nothing"
				if got != nil {
					ran = got.id
				}
				t.Errorf("%s runs %s, want %s", k, ran, c.id)
			}
		}
	}
}

// Edit → Paste arrives as input between frames, where a frame's Context no
// longer reads the clipboard.
func TestPasteCommandAddsLayersCopiedFromAnotherDesign(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	src := ble.NewDocument()
	src.SetDir(t.TempDir())
	src.AddChild(nil, ble.NewNode("card", "rectangle", map[string]any{"name": "Copied card", "width": 40., "height": 40.}))
	from := newCanvas(src)
	from.Sel = []string{"card"}
	raw, _, err := from.clipboardString()
	if err != nil {
		t.Fatal(err)
	}

	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	before := len(a.cv.Doc.Children)
	tt := newTester(a.view, 1440, 900)
	canvas, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	tt.ClickAt(pt(canvas.X+8, canvas.Y+8))
	tt.SetClipboard(raw)
	tt.Command("paste")

	if len(a.cv.Doc.Children) != before+1 || a.cv.Doc.Children[before].Name() != "Copied card" {
		t.Fatalf("paste did not add the copied layer: %d -> %d, status %q", before, len(a.cv.Doc.Children), a.cv.Status)
	}
}
