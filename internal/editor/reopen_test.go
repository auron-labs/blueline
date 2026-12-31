package editor

import "testing"

// macOS reports a visible window while, say, the keyboard shortcuts one is
// open, after the app window has closed.
func TestDockClickReopensTheClosedWindow(t *testing.T) {
	sh := newShell()
	first := sh.openWindow().win
	first.Close()

	sh.reactivate(true)

	if sh.window == nil || sh.window.win == first {
		t.Fatal("the app window did not reopen")
	}
	sh.window.win.Close()
}
