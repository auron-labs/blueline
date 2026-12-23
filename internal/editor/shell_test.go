package editor

import "blueline/internal/ble"

// newCanvas opens doc in an app of its own, with the default preferences.
func newCanvas(doc *ble.Document) *canvas { return newShell().newCanvas(doc) }

// testWindow gives w, and its Home, an app of their own unless they have one.
func testWindow(w *editorWindow) *editorWindow {
	if w.sh == nil && w.dash != nil {
		w.sh = w.dash.sh
	}
	if w.sh == nil {
		w.sh = newShell()
	}
	if w.dash != nil && w.dash.sh == nil {
		w.dash.sh = w.sh
	}
	return w
}

// testDashboard gives d an app of its own.
func testDashboard(d *dashboard) *dashboard {
	d.sh = newShell()
	return d
}
