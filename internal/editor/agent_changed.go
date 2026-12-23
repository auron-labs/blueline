package editor

// agent_changed.go lists the designs the agent's last turn changed under its
// reply, so they are one click away.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"fmt"
	"path/filepath"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// agentChanged lists the changed designs, each opening its design with the
// screens the turn touched outlined. The design in view is highlighted.
func (a *editorApp) agentChanged(changes []toolhost.Change, colors agentPalette) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		components.Text("Changed").Style(s.FontSize(11), s.TextColor(colors.muted))
		for i, change := range changes {
			open := a.doc != nil && docpath.Canonical(a.doc.Path()) == docpath.Canonical(change.Path)
			path := projects.ShortPath(change.Path)
			entry := components.Button("", components.ButtonGhost).Key(fmt.Sprintf("changed-%d", i)).Label("Open "+path).Tooltip(path).
				Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Radius(6), s.Justify(s.Start))
			if open {
				entry.Style(s.Background(colors.raised))
			}
			entry.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					components.Icon(lucide.File()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted), s.NoShrink(true))
					components.Text(docpath.Title(filepath.Base(change.Path))).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					if n := len(change.Screens); n > 0 {
						components.Text(textfmt.Count(n, "screen", "screens")).Style(s.FontSize(11), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
					}
					if open {
						components.Icon(lucide.ArrowRight()).Style(s.Width(14), s.Height(14), s.TextColor(colors.secondary), s.NoShrink(true))
					}
				})
			})
			entry.OnClick(act(func() { a.showChanged(change) }))
		}
	})
}

// showChanged shows the changed design with the screens the turn touched
// outlined.
func (a *editorApp) showChanged(change toolhost.Change) {
	if shown := a.showDesign(change.Path); shown != nil {
		shown.cv.outlineChanged(change.Screens)
	}
}

// showDesign selects the project's open design at path, or opens it, and
// returns its editor, nil when it did not open.
func (a *editorApp) showDesign(path string) *editorApp {
	if open := a.openEditor(path); open != nil {
		open.doc.Select()
		return open
	}
	a.openNavigationDocument(path)
	return a.openEditor(path)
}
