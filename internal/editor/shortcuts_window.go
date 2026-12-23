package editor

// shortcuts_window.go: the keyboard shortcut reference window.

import (
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

type shortcutRow struct{ category, keys string }

func (sh *shell) openShortcuts() {
	if sh.shortcutsWin != nil && !sh.shortcutsWin.IsDestroyed() {
		sh.shortcutsWin.Focus()
		return
	}
	var win *mygo.Window
	win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Keyboard shortcuts",
		Width:     520,
		Height:    740,
		MinWidth:  420,
		MinHeight: 300,
		Content:   ui.View(func() { shortcutsView(sh.prefs.Appearance, shortcutRows(sh.prefs.shortcutReference()), win.Close) }),
	})
	sh.shortcutsWin = win
}

// shortcutRows splits the reference text into one row per line: the category
// followed by its shortcuts.
func shortcutRows(reference string) []shortcutRow {
	var rows []shortcutRow
	for line := range strings.SplitSeq(reference, "\n") {
		category, keys, _ := strings.Cut(line, " ")
		rows = append(rows, shortcutRow{category, strings.TrimSpace(keys)})
	}
	return rows
}

func shortcutsView(appearance string, rows []shortcutRow, closeWindow func()) {
	applyAppearance(appearance)
	colors := palette
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colors.panel), s.Padding(24), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Row().Key("shortcuts-icon").Style(s.Width(48), s.Height(48), s.Radius(10), s.Background(colors.subtle), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				components.Icon(lucide.Sparkles()).Style(s.Width(24), s.Height(24), s.TextColor(colors.accent))
			})
			components.Text("Blueline shortcuts").Style(s.FontWeight(s.Bold), s.FontSize(18))
		})
		ui.ScrollView().Key("shortcuts-rows").Label("Shortcuts").Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for _, row := range rows {
					ui.Row().Key("shortcuts-"+row.category).Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
						components.Text(row.category).Style(s.FontWeight(s.Bold), s.FontSize(12), s.TextColor(colors.muted), s.Width(90), s.AlignSelf(s.Start))
						components.Text(row.keys).Style(s.FontSize(14), s.Grow(1), s.MinWidth(0))
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			components.Button("OK", components.ButtonPrimary).OnClick(closeWindow)
		})
	})
}
