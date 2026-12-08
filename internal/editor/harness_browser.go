package editor

// Seeded browser pane for the mygo-mcp development harness, which cannot run
// a web view: the pane's chrome is real and a drawn page stands in for the
// web content.

import (
	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// HarnessBrowser builds the editor window with the browser pane over the
// canvas and inspector, or closed with its globe button ready to open it.
func HarnessBrowser(open bool) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessEditor(fixtures)
		if err != nil {
			return nil, nil, err
		}
		url := "https://example.com/pricing"
		a.browser = browserPane{
			open: open, addr: url, title: "Pricing", device: browserDevices[3].Label(),
			applied: 1, shotMode: shotModes[1],
			preview: &browserPreview{url: url, drawContent: drawHarnessPage},
		}
		return inWindow(a.view), cleanup, nil
	}
}

func drawHarnessPage() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(8)).Children(func() {
		components.Text("Example").Style(s.FontWeight(s.Bold), s.FontSize(24))
		components.Text("Simple pricing for every team").Style(s.FontSize(40), s.FontWeight(s.Bold))
	})
}
