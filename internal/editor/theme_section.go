package editor

// theme_section.go: the Properties panel's mode rows, which change how
// the canvas shows the whole design or one top-level frame. Neither choice is
// part of the design.

import (
	"blueline/internal/ble"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
func (a *editorApp) designThemeSection() {
	ui.DynamicOn(live(func() string { return fmt.Sprint(designTheme(a.cv.Doc)) }), func(string) { a.designThemes() })
}

func (a *editorApp) designThemes() {
	s := a.cv
	themes, shown := designTheme(s.Doc)
	if len(themes) == 0 {
		return
	}
	inspectorSection("Theme", func() {
		for _, axis := range slices.Sorted(maps.Keys(themes)) {
			themeRow(axis, shown[axis], "", false, func(m *ui.Menu) {
				for _, mode := range themes[axis] {
					m.Item(mode).Checked(mode == shown[axis]).OnClick(act(func() {
						if s.Doc.ThemeOverride == nil {
							s.Doc.ThemeOverride = ble.Theme{}
						}
						s.Doc.ThemeOverride[axis] = mode
						s.InvalidateLayout()
					}))
				}
			})
		}
		themeNote("Every frame uses this unless it sets its own. Select a frame to change it there.")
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
func (a *editorApp) frameThemeSection(sel []*ble.Expanded) {
	current := func() []*ble.Expanded {
		out := make([]*ble.Expanded, len(sel))
		for i, e := range sel {
			out[i] = a.fresh(e)
		}
		return out
	}
	// Keyed by what the section shows, so that its menus stay open while
	// other parts of the editor change.
	key := live(func() string {
		frame := selectedFrame(current())
		themes, shown := designTheme(a.cv.Doc)
		if frame == nil {
			return ""
		}
		id := frame.Node.ID
		return fmt.Sprint(id, themes, shown, a.cv.Doc.FrameThemes[id], frame.Node.NodeTheme())
	})
	ui.DynamicOn(key, func(string) { a.frameThemes(current()) })
}

// frameThemes is one row for each axis, and a note with a reset while the frame
// shows other modes than it would by itself.
func (a *editorApp) frameThemes(sel []*ble.Expanded) {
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
		themeRow(axis, value, source, true, func(m *ui.Menu) {
			m.Item(follow).Checked(override[axis] == "").OnClick(act(func() {
				choose("")
			}))
			m.Separator()
			for _, mode := range themes[axis] {
				m.Item(mode).Checked(override[axis] == mode).OnClick(act(func() {
					choose(mode)
				}))
			}
		})
	}
	if len(replaced) == 0 {
		return
	}
	note := "Overrides the design's " + strings.Join(replaced, ", ") + ". Reset to follow the design again."
	if replacesSaved {
		note = "Overrides the saved " + strings.Join(replaced, ", ") + ". Reset to show it again."
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { themeNote(note) })
		components.IconButton(lucide.RotateCcw(), "Reset theme", components.IconButtonCompact).
			Style(style.TextColor(appPalette().muted)).OnClick(func() { show(nil) })
	})
}

// themeRow is one axis: its name and a field showing the mode, with where the
// mode comes from, that opens the choices. The name stands beside the field or,
// with inside, within it.
func themeRow(axis, mode, source string, inside bool, choices func(*ui.Menu)) {
	p := appPalette()
	name := func() {
		width := style.Of()
		if !inside {
			width = style.Of(style.Width(64), style.FontSize(13))
		}
		components.Text(optionName(axis)).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), width)
	}
	ui.Row().Key("theme-"+axis).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		height := float32(cellHeight)
		if !inside {
			height = 28
			name()
		}
		label := strings.TrimSpace("Theme " + axis + ": " + mode + " " + source)
		open := ui.NewSignal(false)
		field := components.Button("", components.ButtonGhost).Label(label).Style(style.Grow(1), style.MinWidth(0), style.Height(height), style.Padding(0, 8), style.Radius(6), style.Background(p.raised), style.BorderWidth(1), style.BorderColor(p.raised),
			style.When(open.Get, style.BorderColor(p.accent)))
		field.PopoverMenuButton(choices, ui.PopoverMenuButtonOptions{Open: open})
		field.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				if inside {
					name()
				}
				components.Text(mode).Style(style.FontSize(13), style.MinWidth(0), style.SingleLine(true))
				if source != "" {
					components.Text(source).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true))
				}
				ui.Spacer().Style(style.Grow(1))
				components.Icon(lucide.ChevronDown()).Style(style.Width(14), style.Height(14), style.TextColor(p.tertiary))
			})
		})
	})
}

func themeNote(text string) {
	components.Text(text).Style(style.FontSize(12), style.TextColor(appPalette().tertiary), style.Width(style.Fill))
}
