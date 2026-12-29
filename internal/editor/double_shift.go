package editor

// double_shift.go opens the command palette on two taps of Shift alone.
//
// Shift comes from the window's modifiers, which tell of it whatever has the
// focus; ObserveInput hears no key while nothing does. Keys, presses, scrolls
// and text break the taps off.

import (
	"time"

	"github.com/auron-labs/mygo/ui"
)

// doubleShiftInterval is the longest each step of the two taps may take: a
// press to its release, and that release to the next press.
const doubleShiftInterval = 350 * time.Millisecond

type doubleShift struct {
	steps   int // presses and releases of Shift that nothing has broken off
	last    time.Time
	pointer bool // the primary button is down, as for a drag Shift constrains
	dialogs int  // modal dialogs open, under which the window's shortcuts wait
}

var shiftTaps doubleShift

// modifiers takes a change of the modifiers held, and reports whether it ends
// the second tap. It waits for that release so that a tap followed by Shift
// held for a click or a letter is not a double press.
func (d *doubleShift) modifiers(held, before ui.Modifiers, now time.Time) bool {
	if now.Sub(d.last) > doubleShiftInterval {
		d.steps = 0
	}
	d.last = now
	press := before == 0 && held == ui.Shift
	release := before == ui.Shift && held == 0
	switch {
	case d.pointer:
		d.steps = 0
	case press && d.steps%2 == 1: // the release went elsewhere
		d.steps = 1
	case press, release && d.steps%2 == 1:
		d.steps++
	default:
		d.steps = 0
	}
	if d.steps < 4 {
		return false
	}
	d.steps = 0
	return d.dialogs == 0
}

// cancel breaks off the taps so far.
func (d *doubleShift) cancel() { d.steps = 0 }

func (d *doubleShift) observe(ev ui.InputEvent) {
	switch ev.Kind { //nolint:exhaustive // text, composition and menu commands only break the taps off
	case ui.InputPointerDown:
		d.pointer = ev.Button == 0
		d.cancel()
	case ui.InputPointerUp:
		d.pointer = false
		d.cancel()
	case ui.InputKeyDown:
		if ev.Code != ui.CodeShiftLeft && ev.Code != ui.CodeShiftRight {
			d.cancel()
		}
	case ui.InputKeyUp:
	default:
		d.cancel()
	}
}

// observeModal is observeChanges for the panel of a modal dialog.
func observeModal(panel ui.Element) ui.Element {
	shiftTaps.dialogs++
	ui.OnCleanup(func() { shiftTaps.dialogs-- })
	return observeChanges(panel)
}
