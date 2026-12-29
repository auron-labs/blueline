package editor

import (
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// shiftWindow is a window showing an editor, its canvas at the point returned.
func shiftWindow(t *testing.T) (*editorWindow, *ui.Tester, ui.Point) {
	t.Helper()
	shiftTaps = doubleShift{}
	w, tt := editorWindowTester(t)
	canvas, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatalf("no canvas in %v", tt.Texts())
	}
	return w, tt, pt(canvas.X+canvas.W/3, canvas.Y+canvas.H/3)
}

func shiftDown(tt *ui.Tester) { tt.CodeDown(ui.Shift, ui.CodeShiftLeft) }

func shiftUp(tt *ui.Tester) { tt.CodeUp(0, ui.CodeShiftLeft) }

func tapShift(tt *ui.Tester) {
	shiftDown(tt)
	shiftUp(tt)
}

func TestDoubleShiftOpensThePalette(t *testing.T) {
	w, tt, canvas := shiftWindow(t)

	// Nothing has the focus yet.
	tapShift(tt)
	tt.Advance(200 * time.Millisecond)
	shiftDown(tt)
	if w.palette.open {
		t.Fatal("opened before the second tap ended")
	}
	shiftUp(tt)
	tt.Frame()
	if !w.palette.open || !tt.Focused("Search projects and files") {
		t.Fatalf("after two taps: open %v, texts %v", w.palette.open, tt.Texts())
	}

	// Open already, it is left as it is.
	tt.Type("run")
	tapShift(tt)
	tapShift(tt)
	if !w.palette.open || w.palette.query != "run" {
		t.Fatalf("two taps in the palette: open %v, query %q", w.palette.open, w.palette.query)
	}

	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	tt.ClickAt(canvas)
	if !tt.Focused("Design canvas") {
		t.Fatal("the canvas is not focused")
	}
	tapShift(tt)
	tt.CodeDown(ui.Shift, ui.CodeShiftRight)
	tt.CodeUp(0, ui.CodeShiftRight)
	if !w.palette.open {
		t.Fatal("two taps on the canvas did not open it again")
	}
}

func TestDoubleShiftIsBrokenOff(t *testing.T) {
	for name, do := range map[string]func(tt *ui.Tester, canvas ui.Point){
		"one tap": func(tt *ui.Tester, _ ui.Point) { tapShift(tt) },
		"slow second tap": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			tt.Advance(500 * time.Millisecond)
			tapShift(tt)
		},
		"Shift held": func(tt *ui.Tester, _ ui.Point) {
			shiftDown(tt)
			tt.Advance(500 * time.Millisecond)
			shiftUp(tt)
			tapShift(tt)
		},
		"second Shift held": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			shiftDown(tt)
			tt.Advance(500 * time.Millisecond)
			shiftUp(tt)
		},
		"key between": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			tt.Key(0, ui.KeyJ)
			tapShift(tt)
		},
		"Shift and a letter": func(tt *ui.Tester, _ ui.Point) {
			shiftDown(tt)
			tt.Key(ui.Shift, ui.KeyJ)
			shiftUp(tt)
			tapShift(tt)
		},
		"tap then Shift and a letter": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			shiftDown(tt)
			tt.Key(ui.Shift, ui.KeyJ)
			shiftUp(tt)
		},
		"another modifier": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
			tt.CodeUp(0, ui.CodeControlLeft)
			tapShift(tt)
		},
		"Shift with another modifier": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
			tt.CodeDown(ui.Ctrl|ui.Shift, ui.CodeShiftLeft)
			tt.CodeUp(ui.Ctrl, ui.CodeShiftLeft)
			tt.CodeUp(0, ui.CodeControlLeft)
		},
		"click between": func(tt *ui.Tester, canvas ui.Point) {
			tapShift(tt)
			tt.ClickAt(canvas)
			tapShift(tt)
		},
		"Shift+click": func(tt *ui.Tester, canvas ui.Point) {
			shiftDown(tt)
			tt.Press(canvas, ui.Shift)
			tt.Release(canvas)
			shiftUp(tt)
			tapShift(tt)
		},
		"tap then Shift+drag": func(tt *ui.Tester, canvas ui.Point) {
			tapShift(tt)
			shiftDown(tt)
			tt.Press(canvas, ui.Shift)
			tt.MoveTo(pt(canvas.X+60, canvas.Y+40))
			tt.Release(pt(canvas.X+60, canvas.Y+40))
			shiftUp(tt)
		},
		"Shift tapped during a drag": func(tt *ui.Tester, canvas ui.Point) {
			tt.Press(canvas, 0)
			tt.MoveTo(pt(canvas.X+60, canvas.Y+40))
			tapShift(tt)
			tapShift(tt)
			tt.Release(pt(canvas.X+60, canvas.Y+40))
		},
		"scroll on the canvas": func(tt *ui.Tester, canvas ui.Point) {
			tapShift(tt)
			tt.Scroll(canvas, 0, 40)
			tapShift(tt)
		},
		"Shift+scroll": func(tt *ui.Tester, canvas ui.Point) {
			shiftDown(tt)
			tt.Wheel(canvas, 0, 40, true, ui.Shift)
			shiftUp(tt)
			tapShift(tt)
		},
		"scroll on the sidebar": func(tt *ui.Tester, _ ui.Point) {
			tapShift(tt)
			tt.Scroll(pt(40, 400), 0, 40)
			tapShift(tt)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, tt, canvas := shiftWindow(t)
			do(tt, canvas)
			if w.palette.open {
				t.Fatal("the palette opened")
			}
			// What broke them off does not stay with the next two taps.
			tt.Advance(time.Second)
			tapShift(tt)
			tapShift(tt)
			if !w.palette.open {
				t.Fatal("two taps after it did not open the palette")
			}
		})
	}
}

// A menu's popup is outside what observes input.
func TestDoubleShiftIsBrokenOffByAPressInAMenu(t *testing.T) {
	w, tt, _ := shiftWindow(t)
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tapShift(tt)
	if err := tt.Click("Zoom to 100%"); err != nil {
		t.Fatal(err)
	}
	tapShift(tt)
	if w.palette.open {
		t.Fatal("the palette opened")
	}
}

func TestDoubleShiftInATextField(t *testing.T) {
	w, tt, _ := shiftWindow(t)
	if err := tt.Click("Search designs"); err != nil {
		t.Fatal(err)
	}
	// Typing that comes as text alone, as from an input method.
	tapShift(tt)
	tt.Type("a")
	tapShift(tt)
	if w.palette.open {
		t.Fatal("typing between the taps did not break them off")
	}
	tt.Advance(time.Second)
	tapShift(tt)
	tapShift(tt)
	if !w.palette.open {
		t.Fatal("two taps in a field did not open the palette")
	}
}

func TestDoubleShiftWaitsForAModalDialog(t *testing.T) {
	w, tt, _ := shiftWindow(t)
	w.nav.deleting = "Old.ble"
	settle(tt)
	// A press on the dialog's text leaves nothing focused.
	if err := tt.Click("Delete Old.ble?"); err != nil {
		t.Fatal(err)
	}
	tapShift(tt)
	tapShift(tt)
	if w.palette.open {
		t.Fatal("the palette opened over a dialog")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if w.nav.deleting != "" {
		t.Fatal("the dialog stayed open")
	}
	tapShift(tt)
	tapShift(tt)
	if !w.palette.open {
		t.Fatal("two taps after the dialog closed did not open the palette")
	}
}

func TestDoubleShiftWaitsForAShortcutBeingRecorded(t *testing.T) {
	record := func(t *testing.T, w *editorWindow, tt *ui.Tester) {
		t.Helper()
		w.home, w.settings = true, true
		w.prefs.tab, w.prefs.search = "Keyboard", "Duplicate"
		settle(tt)
		if err := tt.Click("Change shortcut for Duplicate"); err != nil {
			t.Fatal(err)
		}
	}
	for name, stop := range map[string]func(t *testing.T, w *editorWindow, tt *ui.Tester){
		"a shortcut set": func(_ *testing.T, _ *editorWindow, tt *ui.Tester) { tt.Key(ui.Cmd|ui.Alt, ui.KeyJ) },
		"Esc":            func(_ *testing.T, _ *editorWindow, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) },
		"another settings page": func(t *testing.T, _ *editorWindow, tt *ui.Tester) {
			if err := tt.Click("General"); err != nil {
				t.Fatal(err)
			}
		},
		// Without input, which would itself break the taps off.
		"Settings left": func(_ *testing.T, w *editorWindow, tt *ui.Tester) {
			w.leaveHome()
			settle(tt)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, tt, _ := shiftWindow(t)
			record(t, w, tt)
			tapShift(tt)
			tapShift(tt)
			if w.palette.open {
				t.Fatal("the palette opened over the recording")
			}
			tapShift(tt)
			stop(t, w, tt)
			tapShift(tt)
			if w.palette.open {
				t.Fatal("a tap made while recording counted")
			}
			tt.Advance(time.Second)
			tapShift(tt)
			tapShift(tt)
			if !w.palette.open {
				t.Fatal("two taps after recording did not open the palette")
			}
		})
	}

	t.Run("the window closed", func(t *testing.T) {
		w, tt, _ := shiftWindow(t)
		record(t, w, tt)
		tt.Close()
		w, tt = editorWindowTester(t)
		tapShift(tt)
		tapShift(tt)
		if !w.palette.open {
			t.Fatal("two taps in a new window did not open the palette")
		}
	})
}
