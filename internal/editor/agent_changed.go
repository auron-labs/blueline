package editor

// agent_changed.go lists the designs the agent's last turn changed under its
// reply, so they are one click away.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"fmt"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// agentChanged lists the designs paths names, each opening its design.
func (a *editorApp) agentChanged(paths []string, colors agentPalette) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		components.Text("Changed").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(colors.muted))
		for i, path := range paths {
			name := projects.ShortPath(path)
			entry := components.Button("", components.ButtonGhost).Key(fmt.Sprintf("changed-%d", i)).Label("Open "+name).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Radius(6), s.Justify(s.Start))
			entry.Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					components.Icon(lucide.File()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
					components.Text(name).Style(s.FontSize(13), s.TextColor(colors.secondary), s.SingleLine(true))
				})
			})
			entry.OnClick(func() {
				a.showDesign(path)
			})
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
