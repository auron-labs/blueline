package editor

// theme_section.go: the Properties panel's Theme section, which changes how
// the canvas shows the whole design or one top-level frame. Neither choice is
// part of the design.

import (
	"blueline/internal/ble"
	"maps"
	"slices"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// designTheme is every theme axis the design has modes for, and the mode the
// whole design shows on each.
func designTheme(d *ble.Document) (themes map[string][]string, shown ble.Theme) {
	themes = d.AvailableThemes()
	maps.DeleteFunc(themes, func(_ string, modes []string) bool { return len(modes) == 0 })
	current := d.DefaultTheme()
	shown = ble.Theme{}
	for axis, modes := range themes {
		shown[axis] = current[axis]
		if shown[axis] == "" {
			shown[axis] = modes[0]
		}
	}
	return themes, shown
}

// designThemeSection chooses the modes the whole design shows.
func (a *editorApp) designThemeSection(c *ui.Context) {
	s := a.cv
	themes, shown := designTheme(s.Doc)
	if len(themes) == 0 {
		return
	}
	inspectorSection(c, "Theme", func() {
		for _, axis := range slices.Sorted(maps.Keys(themes)) {
			themeRow(c, axis, shown[axis], "", func(m *ui.Menu) {
				for _, mode := range themes[axis] {
					if m.Item(mode).Checked(mode == shown[axis]).Chosen() {
						if s.Doc.ThemeOverride == nil {
							s.Doc.ThemeOverride = ble.Theme{}
						}
						s.Doc.ThemeOverride[axis] = mode
						s.InvalidateLayout()
					}
				}
			})
		}
		themeNote(c, "Every frame uses this unless it sets its own. Select a frame to change it there.")
	})
}

// selectedFrame is the top-level frame that is, or holds, every selected
// layer; nil when there is no such frame.
func selectedFrame(sel []*ble.Expanded) *ble.Expanded {
	var frame *ble.Expanded
	for _, e := range sel {
		for e.Parent != nil {
			e = e.Parent
		}
		if e.Node.Type != "frame" || frame != nil && e != frame {
			return nil
		}
		frame = e
	}
	return frame
}

// frameThemeSection shows the selection's top-level frame in other modes than
// the rest of the design.
func (a *editorApp) frameThemeSection(c *ui.Context, sel []*ble.Expanded) {
	s := a.cv
	frame := selectedFrame(sel)
	themes, shown := designTheme(s.Doc)
	if frame == nil || len(themes) == 0 {
		return
	}
	id := frame.Node.ID
	override, saved := s.Doc.FrameThemes[id], frame.Node.NodeTheme()
	show := func(theme ble.Theme) {
		s.Doc.SetFrameTheme(id, theme)
		s.InvalidateLayout()
	}

	// What each overridden axis would show without the override.
	var replaced []string
	replacesSaved := false
	for _, axis := range slices.Sorted(maps.Keys(themes)) {
		if override[axis] == "" {
			continue
		}
		if saved[axis] != "" {
			replaced, replacesSaved = append(replaced, saved[axis]), true
			continue
		}
		replaced = append(replaced, shown[axis])
	}
	o := sectionOptions{}
	if len(replaced) > 0 {
		o.action = func() {
			components.IconButton(c, lucide.RotateCcw(), "Reset theme", components.IconButtonCompact).
				TextColor(appPalette(c).muted).OnClick(func() { show(nil) })
		}
	}
	sectionWith(c, "Theme", o, func() {
		for _, axis := range slices.Sorted(maps.Keys(themes)) {
			value, source := override[axis], ""
			follow := "Same as design (" + shown[axis] + ")"
			if saved[axis] != "" {
				follow = "As saved (" + saved[axis] + ")"
			}
			switch {
			case value != "":
			case saved[axis] != "":
				value, source = saved[axis], "saved on frame"
			default:
				value, source = shown[axis], "from design"
			}
			choose := func(mode string) {
				next := maps.Clone(override)
				if next == nil {
					next = ble.Theme{}
				}
				if mode == "" {
					delete(next, axis)
				} else {
					next[axis] = mode
				}
				show(next)
			}
			themeRow(c, axis, value, source, func(m *ui.Menu) {
				if m.Item(follow).Checked(override[axis] == "").Chosen() {
					choose("")
				}
				m.Separator()
				for _, mode := range themes[axis] {
					if m.Item(mode).Checked(override[axis] == mode).Chosen() {
						choose(mode)
					}
				}
			})
		}
		switch {
		case len(replaced) == 0:
			themeNote(c, "Only this frame and its contents.")
		case replacesSaved:
			themeNote(c, "Overrides the saved "+strings.Join(replaced, ", ")+". Reset to show it again.")
		default:
			themeNote(c, "Overrides the design's "+strings.Join(replaced, ", ")+". Reset to follow the design again.")
		}
	})
}

// themeRow is one axis: its name and a field showing the mode, with where the
// mode comes from, that opens the choices.
func themeRow(c *ui.Context, axis, mode, source string, choices func(*ui.Menu)) {
	p := appPalette(c)
	name := optionName(axis)
	ui.Row(c.Key("theme-" + axis)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, name).FontSize(13).TextColor(p.muted).Width(64).SingleLine()
		label := strings.TrimSpace("Theme " + axis + ": " + mode + " " + source)
		field := components.Button(c, "", components.ButtonGhost).Label(label).Grow(1).MinWidth(0).
			Height(28).Padding(0, 8).Radius(6).Background(p.raised).Border(1, p.raised)
		open := ui.Local(field, "open", func() bool { return false })
		field.PopoverMenuButton(choices, ui.PopoverMenuButtonOptions{Open: open})
		if *open {
			field.Border(1, p.accent)
		}
		field.Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				components.Text(c, mode).FontSize(13).MinWidth(0).SingleLine()
				if source != "" {
					components.Text(c, source).FontSize(12).TextColor(p.tertiary).SingleLine()
				}
				ui.Spacer(c).Grow(1)
				components.Icon(c, lucide.ChevronDown()).Size(14, 14).TextColor(p.tertiary)
			})
		})
	})
}

func themeNote(c *ui.Context, text string) {
	components.Text(c, text).FontSize(12).TextColor(appPalette(c).tertiary).FillWidth().Wrap()
}
