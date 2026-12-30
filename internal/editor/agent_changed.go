package editor

// agent_changed.go lists the designs the agent's last turn changed under its
// reply, so they are one click away.

import (
	"blueline/internal/docpath"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// agentChanged lists the changed designs, each opening its design with the
// screens the turn touched outlined. The design in view is marked.
func (a *editorApp) agentChanged(state *chat.SummaryState, changes []toolhost.Change, colors agentPalette) {
	items := make([]chat.SummaryItem, len(changes))
	for i, change := range changes {
		open := live(func() bool {
			return a.doc != nil && docpath.Canonical(a.doc.Path()) == docpath.Canonical(change.Path)
		})
		items[i] = chat.SummaryItem{ID: change.Path, Label: docpath.Title(filepath.Base(change.Path)), Metadata: func() {
			if n := len(change.Screens); n > 0 {
				components.Text(textfmt.Count(n, "screen", "screens")).Style(style12(colors.muted))
			}
			ui.Show(open, func() {
				components.Icon(lucide.Eye()).Label("In view").Style(s.Width(14), s.Height(14), s.TextColor(colors.secondary))
			})
		}}
	}
	chat.ResultSummary(state, chat.SummaryOptions{
		Title: "Changed " + textfmt.Count(len(changes), "design", "designs"), Items: items,
		MoreLabel: "Show all", LessLabel: "Show fewer",
		OnSelect: func(path string) {
			i := slices.IndexFunc(changes, func(change toolhost.Change) bool { return change.Path == path })
			act(func() { a.showChanged(changes[i]) })()
		},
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
