package editor

// agent_changed.go lists the designs the agent's last turn changed under its
// reply, so they are one click away.

import (
	"blueline/internal/ble"
	"fmt"
	"path/filepath"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// agentChanged lists the designs paths names, each opening its design.
func (a *editorApp) agentChanged(c *ui.Context, paths []string, colors agentPalette) {
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		components.Text(c, "Changed").FontSize(11).FontWeight(500).TextColor(colors.muted)
		for i, path := range paths {
			name := filepath.Base(path)
			entry := components.Button(c.Key(fmt.Sprintf("changed-%d", i)), "", components.ButtonGhost).Label("Open "+name).FillWidth().Height(28).Padding(0, 8).Radius(6).Justify(ui.Start)
			entry.Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					components.Icon(c, lucide.File()).Size(14, 14).TextColor(colors.muted)
					components.Text(c, name).FontSize(13).TextColor(colors.secondary).SingleLine()
				})
			})
			if entry.Clicked() {
				a.showDesign(path)
			}
		}
	})
}

// showDesign selects the project's open tab for path, or opens the design.
func (a *editorApp) showDesign(path string) {
	want := ble.CanonicalDocumentPath(path)
	if a.space != nil {
		for _, tab := range a.space.tabs {
			if ble.CanonicalDocumentPath(tab.doc.Path()) == want {
				tab.doc.Select()
				return
			}
		}
	}
	a.openNavigationDocument(path)
}
