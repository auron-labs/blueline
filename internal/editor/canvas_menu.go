package editor

import (
	"blueline/internal/ble"
	"math"
	"slices"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
)

// menuEntry is one row of a layer's context menu, shared by the Layers
// panel (a ui.Menu) and the canvas (a drawn popup).
type menuEntry struct {
	label    string
	disabled bool
	run      func()
	divider  bool // a separator; the rest is unused
}

// renderMenu shows entries in a context menu and runs the one chosen.
func renderMenu(m *ui.Menu, entries []menuEntry) {
	for _, en := range entries {
		if en.divider {
			m.Separator()
		} else if m.Item(en.label).Disabled(en.disabled).Chosen() {
			en.run()
		}
	}
}

// layerMenuEntries are the operations on layer e, whose Layers path is id.
// pick runs before those that act on the selection, to make the selection
// what the menu is for.
func (a *editorApp) layerMenuEntries(e *ble.Expanded, _ string, pick func()) []menuEntry {
	s := a.cv
	hidden := !e.Node.BoolOr("enabled", true)
	var entries []menuEntry
	if len(e.Children) > 0 {
		entries = append(entries, menuEntry{label: "Enter", run: func() { s.enterNode(e) }})
	}
	return append(entries,
		menuEntry{label: "Duplicate", run: func() { pick(); s.duplicate() }},
		menuEntry{label: "Move to Design…", disabled: len(a.moveTargets()) == 0, run: func() { pick(); a.openMoveDialog() }},
		menuEntry{label: hiddenText(hidden), run: func() {
			a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", hidden) }))
		}},
		menuEntry{label: "Compare with Before", disabled: s.compareSteps() == 0, run: func() { pick(); s.startCompare() }},
		menuEntry{label: "Export…", run: func() { pick(); a.exportLayer(e) }},
		menuEntry{divider: true},
		menuEntry{label: "Group", run: func() { pick(); s.groupSelection() }},
		menuEntry{label: "Delete", run: func() { pick(); s.deleteSelection() }},
	)
}

// canvasMenuState is the context menu opened on the canvas by a right click.
type canvasMenuState struct {
	open bool
	at   P      // where it opened, in the canvas's own axes
	id   string // the layer it opened on
}

// secondaryClickTolerance is how far, in pixels, a right-button press may
// move and still be a click rather than a pan.
const secondaryClickTolerance = 3

// openCanvasMenu opens the context menu for the selected layer under pt,
// else selects the layer a click would and opens it for that. Nothing opens
// over empty canvas.
func (a *editorApp) openCanvasMenu(pt P) {
	s := a.cv
	e := s.hit(s.toDoc(pt))
	if e == nil {
		return
	}
	// hit drills below a selected container, which would swap it for a child.
	// The entered container is only the scope being worked in, so stop there.
	for cur := e; cur != nil && cur.Path() != s.Enter; cur = cur.Parent {
		if slices.Contains(s.Sel, cur.Path()) {
			e = cur
			break
		}
	}
	id := e.Path()
	if !slices.Contains(s.Sel, id) {
		s.Sel = []string{id}
	}
	a.canvasMenu = canvasMenuState{open: true, at: pt, id: id}
}

// canvasMenuEntries are the clipboard commands and the layer operations for
// the layer the canvas menu opened on.
func (a *editorApp) canvasMenuEntries(c *ui.Context, e *ble.Expanded) []menuEntry {
	s := a.cv
	command := func(label, id string) menuEntry {
		return menuEntry{label: label, run: func() { s.editCommand(c, id) }}
	}
	rest := a.layerMenuEntries(e, e.Path(), func() {})
	entries := make([]menuEntry, 0, 4+len(rest))
	entries = append(entries,
		command("Cut", "cut"), command("Copy", "copy"), command("Paste", "paste"),
		menuEntry{divider: true})
	return append(entries, rest...)
}

// canvasContextMenu draws the menu openCanvasMenu opened, at the click.
func (a *editorApp) canvasContextMenu(c *ui.Context) {
	menu := &a.canvasMenu
	if !menu.open {
		return
	}
	e := a.cv.FindPath(menu.id)
	if e == nil {
		menu.open = false
		return
	}
	p := appPalette(c)
	anchor := ui.Box(c.Key("canvas-menu")).Absolute().Left(float32(menu.at.X)).Top(float32(menu.at.Y)).Size(1, 1)
	parts := ui.ContextMenuBase(c, anchor, &menu.open)
	parts.Popup(func(panel ui.Element) {
		panel.MinWidth(176).Padding(4).Radius(8).Background(p.panel).Border(1, p.border)
		for _, en := range a.canvasMenuEntries(c, e) {
			if en.divider {
				ui.Box(c).FillWidth().Height(1).Margin(4, 0).Background(p.border)
				continue
			}
			item := parts.Item().Padding(6, 10).Radius(4).Label(en.label)
			if en.disabled {
				item.Disabled(true).TextColor(p.muted)
			} else if item.Highlighted() {
				item.Background(p.raised)
			}
			item.Children(func() { components.Text(c, en.label).FontSize(13) })
			if item.Clicked() && !en.disabled {
				en.run()
			}
		}
	})
}

func dragDistance(a, b P) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
