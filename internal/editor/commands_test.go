package editor

import (
	"blueline/internal/ble"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestKeyPressRunsAtMostOneCommand(t *testing.T) {
	for key := ui.Key(0); key < 256; key++ {
		for mods := ui.Modifiers(0); mods < 16; mods++ {
			ev := ui.InputEvent{Key: key, Mods: mods}
			var ids []string
			for _, c := range commands {
				if c.run == nil && c.try == nil {
					continue
				}
				for _, sc := range c.shortcuts() {
					if sc.matches(ev) {
						ids = append(ids, c.id)
						break
					}
				}
			}
			if len(ids) > 1 {
				t.Errorf("key %d with modifiers %d runs %v", key, mods, ids)
			}
		}
	}
}

// Edit → Paste arrives as input between frames, where a frame's Context no
// longer reads the clipboard.
func TestPasteCommandAddsLayersCopiedFromAnotherDesign(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	prefs := appPrefs
	t.Cleanup(func() { appPrefs = prefs })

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
