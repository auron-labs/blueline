//go:build harness

package editor

// Seeded browser pane for the mygo-mcp development harness, which cannot run
// a web view: the pane's chrome is real and a drawn page stands in for the
// web content.

import (
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// harnessBrowser builds the editor window with the browser pane over the
// canvas and inspector, or closed with its globe button ready to open it.
func harnessBrowser(open bool) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
		view, cleanup, _, err := seedBrowser(fixtures, open)
		return view, cleanup, err
	}
}

func seedBrowser(fixtures string, open bool) (view func(), cleanup func(), a *editorApp, err error) {
	a, cleanup, err = newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, nil, err
	}
	url := "https://example.com/pricing"
	a.browser = browserPane{
		open: open, addr: url, device: browserDevices[3].Label(),
		applied: 1, shotMode: shotModes[1], timing: loadTimer{took: 800 * time.Millisecond},
		preview: &browserPreview{url: url, drawContent: drawHarnessPage},
	}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, a, nil
}

// harnessBrowserPicking builds the open browser pane while it waits for an
// element to be picked in the page.
func harnessBrowserPicking(fixtures string) (view func(), cleanup func(), err error) {
	view, cleanup, a, err := seedBrowser(fixtures, true)
	if err != nil {
		return nil, nil, err
	}
	a.browser.picking, a.browser.stopPick = true, func() {}
	return view, cleanup, nil
}

func drawHarnessPage() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(8)).Children(func() {
		components.Text("Example").Style(s.FontWeight(s.Bold), s.FontSize(24))
		components.Text("Simple pricing for every team").Style(s.FontSize(40), s.FontWeight(s.Bold))
	})
}
