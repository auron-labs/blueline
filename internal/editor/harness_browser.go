package editor

// Seeded browser pane for the mygo-mcp development harness, which cannot run
// a web view: the pane's chrome is real and a drawn page stands in for the
// web content.

import (
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
)

// HarnessBrowser builds the editor window with the browser pane over the
// canvas and inspector, or closed with its globe button ready to open it.
func HarnessBrowser(open bool) func(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	return func(fixtures string) (func(*ui.Context), func(), error) {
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
		return a.view, cleanup, nil
	}
}

func drawHarnessPage(c *ui.Context) {
	ui.Column(c).Fill().Padding(24).Gap(8).Children(func() {
		components.Text(c, "Example").Bold().FontSize(24)
		components.Text(c, "Simple pricing for every team").FontSize(40).Bold()
	})
}
