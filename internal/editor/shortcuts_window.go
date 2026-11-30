package editor

// shortcuts_window.go: the keyboard shortcut reference window.

import (
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type shortcutRow struct{ category, keys string }

var shortcutsWin *mygo.Window

func openShortcuts() {
	if shortcutsWin != nil && !shortcutsWin.IsDestroyed() {
		shortcutsWin.Focus()
		return
	}
	rows := shortcutRows(shortcutReference)
	var win *mygo.Window
	win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Keyboard shortcuts",
		Width:     520,
		Height:    740,
		MinWidth:  420,
		MinHeight: 300,
		Content:   ui.View(func(c *ui.Context) { shortcutsView(c, rows, win.Close) }),
	})
	shortcutsWin = win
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

func shortcutsView(c *ui.Context, rows []shortcutRow, closeWindow func()) {
	applyAppearance(c)
	colors := appPalette(c)
	ui.Column(c).Fill().Background(colors.panel).Padding(24).Gap(16).Children(func() {
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("shortcuts-icon")).Size(48, 48).Radius(10).Background(colors.subtle).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				components.Icon(c, lucide.Sparkles()).Size(24, 24).TextColor(colors.accent)
			})
			components.Text(c, "Blueline shortcuts").Bold().FontSize(18)
		})
		ui.Scroll(c.Key("shortcuts-rows")).Label("Shortcuts").Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				for _, row := range rows {
					ui.Row(c.Key("shortcuts-" + row.category)).FillWidth().Gap(16).Children(func() {
						components.Text(c, row.category).Bold().FontSize(12).TextColor(colors.muted).Width(90).AlignSelf(ui.Start)
						components.Text(c, row.keys).Wrap().FontSize(14).Grow(1).MinWidth(0)
					})
				}
			})
		})
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			components.Button(c, "OK", components.ButtonPrimary).OnClick(closeWindow)
		})
	})
}
