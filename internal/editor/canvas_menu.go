package editor

import (
	"blueline/internal/ble"
	"math"
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
		} else {
			m.Item(en.label).Disabled(en.disabled).OnClick(act(en.run))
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
func (a *editorApp) canvasMenuEntries(e *ble.Expanded) []menuEntry {
	s := a.cv
	command := func(label, id string) menuEntry {
		return menuEntry{label: label, run: func() { s.editCommand(id) }}
	}
	rest := a.layerMenuEntries(e, e.Path(), func() {})
	entries := make([]menuEntry, 0, 6+len(rest))
	if slot := s.emptySlotAt(a.canvasMenu.at); slot != nil {
		path := slot.Path()
		entries = append(entries, menuEntry{label: "Choose picture…", run: func() { a.choosePicture(path) }}, menuEntry{divider: true})
	}
	entries = append(entries,
		command("Cut", "cut"), command("Copy", "copy"), command("Paste", "paste"),
		menuEntry{divider: true})
	return append(entries, rest...)
}

// canvasContextMenu draws the menu openCanvasMenu opened, at the click.
func (a *editorApp) canvasContextMenu() {
	menu := &a.canvasMenu
	p := appPalette()
	open := bound(func() bool { return menu.open }, func(v bool) { menu.open = v })
	anchor := ui.Box().Key("canvas-menu").Style(style.Position(style.Absolute), style.Width(0), style.Height(0),
		style.Dynamic(live(func() style.Attr { return style.Left(float32(menu.at.X)) })),
		style.Dynamic(live(func() style.Attr { return style.Top(float32(menu.at.Y)) })))
	// ContextMenuBase places its menu only when anchor itself is right-clicked.
	// This one is opened from the canvas, so it is placed by anchor instead.
	parts := anchor.MenuBase(open)
	anchor.TabStop(false)
	parts.Popup(func(panel ui.Element) {
		observeChanges(panel)
		panel.Style(style.MinWidth(176), style.Padding(4), style.Radius(8), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border))
		e := a.cv.FindPath(menu.id)
		if e == nil {
			menu.open = false
			return
		}
		for _, en := range a.canvasMenuEntries(e) {
			if en.divider {
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(4, 0), style.Background(p.border))
				continue
			}
			item := parts.Item().Label(en.label).Style(style.Padding(6, 10), style.Radius(4), style.Focused(style.Background(p.raised)))
			if en.disabled {
				item.Disabled(true).Style(style.TextColor(p.muted))
			} else {
				item.OnClick(act(en.run))
			}
			item.Children(func() { components.Text(en.label).Style(style.FontSize(13)) })
		}
		a.designMenuGroup(parts, e)
	}, ui.Placement{})
}

// designMenuGroup offers design passes for the selection the menu opened on.
func (a *editorApp) designMenuGroup(parts *ui.MenuParts, e *ble.Expanded) {
	p := appPalette()
	blocked := a.designCommandsBlocked()
	item := func(label, request string) ui.Element {
		item := parts.Item().Label(label).Style(style.Padding(6, 10), style.Radius(4), style.Focused(style.Background(p.raised)))
		if blocked {
			item.Disabled(true).Style(style.TextColor(p.muted))
		} else {
			item.OnClick(act(func() { a.runDesignCommand(request) }))
		}
		return item
	}
	divider := func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(4, 0), style.Background(p.border))
	}
	divider()
	components.Text("Design").Style(style.Padding(4, 10, 2), style.FontSize(12), style.TextColor(p.muted))
	if name, ok := directionTile(e); ok {
		item("Use this direction", "Use this direction: "+name).Children(func() { components.Text("Use this direction").Style(style.FontSize(13)) })
		divider()
	}
	for _, verb := range canvasCommands {
		c := commandFor(verb)
		item(c.label, "/"+verb).Children(func() { components.Text(c.label).Style(style.FontSize(13)) })
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Padding(2, 4)).Children(func() {
		for _, pair := range []struct {
			verb string
			icon *ui.SVG
		}{{"bolder", lucide.ArrowUp()}, {"quieter", lucide.ArrowDown()}} {
			c := commandFor(pair.verb)
			item(c.label, "/"+pair.verb).Style(style.Grow(1), style.BorderWidth(1), style.BorderColor(p.border), style.Padding(5, 8)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Justify(style.Center), style.Width(style.Fill)).Children(func() {
					components.Icon(pair.icon).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
					components.Text(c.label).Style(style.FontSize(13))
				})
			})
		}
	})
}

func dragDistance(a, b P) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
