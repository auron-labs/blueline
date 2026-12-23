package editor

// design_system_artwork.go is the catalogue's sections that show what the system
// draws: the text style rows and the component tiles. Choosing one edits it in
// the inspector.

import (
	"blueline/internal/ble"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// textStyleNaming is the tokenNaming kind of a text style to add.
const textStyleNaming = "text style"

// textStyleNames are the text styles the search finds, in order of their group.
func (a *editorApp) textStyleNames() []string {
	styles := a.cv.Doc.DesignSystem().TextStyles
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(styles)), func(name string) bool {
		return !a.matches(name, styles[name].Group, styles[name].Description)
	})
	sortByGroup(names, a.textStyleGroupName)
	return names
}

func (a *editorApp) textStyleGroupName(name string) string {
	return a.cv.Doc.DesignSystem().TextStyles[name].Group
}

// componentIDs are the components the search finds, in order of their group.
func (a *editorApp) componentIDs() []string {
	var ids []string
	for _, component := range a.cv.Doc.Components() {
		metadata := a.cv.Doc.DesignSystem().Components[component.ID]
		if a.matches(component.Name(), component.ID, metadata.Group, metadata.Description) {
			ids = append(ids, component.ID)
		}
	}
	sortByGroup(ids, a.componentGroupName)
	return ids
}

func (a *editorApp) componentGroupName(id string) string {
	return a.cv.Doc.DesignSystem().Components[id].Group
}

// catalogueGroupList is a group's folding heading and, while it is open, body.
func (a *editorApp) catalogueGroupList(group catalogueGroup, body func()) {
	ui.Column().Key("group-"+group.name).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
		if a.groupToggle(group.name, group.count()) {
			body()
		}
	})
}

// artworkHeading is a section heading with the preview choices and the action
// that makes another of what the section lists.
func (a *editorApp) artworkHeading(title, description string, action func()) {
	a.catalogueHeading(title, description, func() {
		ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
			a.artworkControls()
			action()
		})
	})
}

func (a *editorApp) catalogueTypography() {
	a.artworkHeading(sectionTypography, "Specimens use the same fonts and measurement as Canvas.", func() {
		components.Button("New text style", components.ButtonPrimary).Style(s.Height(28)).OnClick(func() {
			a.catalogue.naming = &tokenNaming{kind: textStyleNaming}
		})
	})
	if n := a.catalogue.naming; n != nil && n.kind == textStyleNaming {
		ui.Row().Key("new-text-style").Style(s.Width(s.Fill), s.Padding(0, 12), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(212), s.MinWidth(0), s.Gap(4)).Children(func() {
				a.namingField(n, "New text style name", a.submitTextStyleName)
			})
			components.Text("Enter to add").Style(s.FontSize(12), s.TextColor(appPalette().muted))
		})
	}
	names := a.textStyleNames()
	if len(names) == 0 {
		components.Text("No text styles yet.").Style(s.TextColor(appPalette().muted))
		return
	}
	for _, group := range groupRuns(names, a.textStyleGroupName) {
		a.catalogueGroupList(group, func() {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2)).Children(func() {
				for _, name := range group.names {
					a.textStyleRow(name)
				}
			})
		})
	}
}

// submitTextStyleName adds the text style as named and selects it, keeping the
// field open with the reason when it cannot.
func (a *editorApp) submitTextStyleName() {
	n := a.catalogue.naming
	if n == nil {
		return
	}
	name := strings.TrimSpace(n.name)
	err := errors.New("type a name for the text style")
	if name != "" {
		err = a.catalogueEdit("Add text style", "", func(d *ble.Document) error { return d.AddCatalogueTextStyle(name) })
	}
	if err != nil {
		n.err = err.Error()
		return
	}
	delete(a.catalogue.collapsed, a.groupKey(a.textStyleGroupName(name)))
	a.selectItem(kindTextStyle, name)
}

// textStyleRow is a text style's name and main properties, a specimen of it and
// its usage note.
func (a *editorApp) textStyleRow(name string) {
	p := appPalette()
	style := a.cv.Doc.DesignSystem().TextStyles[name]
	theme := a.catalogueTheme()
	value := func(property string) any {
		value, err := a.cv.Doc.Eval(style.Properties[property], theme)
		if err != nil {
			return nil
		}
		return value
	}
	details := func() string {
		var parts []string
		for _, property := range []string{"fontFamily", "fontSize", "fontWeight"} {
			if text := tokenString(value(property)); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, " · ")
	}
	height := func() float32 {
		size, _ := ble.Number(value("fontSize"))
		return max(40, float32(size)*1.3+8)
	}
	row := components.Button("", components.ButtonGhost).Key(name).Label("Select text style "+name).Selected(a.selected(kindTextStyle, name)).
		Style(s.Width(s.Fill), s.MinWidth(0), s.Height(s.Auto), s.Padding(6, 12), s.Radius(6), s.TextAlign(s.Start), s.Checked(s.Background(p.subtle), s.TextColor(p.text)))
	row.OnClick(func() { a.selectItem(kindTextStyle, name) })
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(212), s.MinWidth(0), s.Gap(2)).Children(func() {
				components.Text(name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
				ui.Text(live(details)).Style(s.FontSize(12), s.TextColor(p.tertiary), s.SingleLine(true))
			})
			ui.Column().Style(s.Grow(7), s.Basis(0), s.MinWidth(0)).Children(func() {
				a.cataloguePreviewBox("Text specimen "+name, textSpecimen(style), fitSpecimen).Style(s.Height(live(height)))
			})
			ui.Column().Style(s.Grow(3), s.Basis(0), s.MinWidth(0), s.MaxWidth(260), s.Padding(0, 0, 0, 12)).Children(func() {
				ui.Text(live(func() string { return a.cv.Doc.DesignSystem().TextStyles[name].Description })).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			})
		})
	})
}

func (a *editorApp) catalogueComponents() {
	a.artworkHeading(sectionComponents, "Live artwork from Canvas. Select one to edit its notes, or open it in Canvas to change it.", func() {
		components.Button("Create in Canvas", components.ButtonSecondary).Style(s.Height(28)).OnClick(func() {
			a.catalogue.view = 1
			a.sidebarTab = "Layers"
			a.cv.showInspector = true
		})
	})
	ids := a.componentIDs()
	if len(ids) == 0 {
		components.Text("No components yet. Create artwork in Canvas, select it, then choose Create component.").Style(s.TextColor(appPalette().muted))
		return
	}
	for _, group := range groupRuns(ids, a.componentGroupName) {
		a.catalogueGroupList(group, func() {
			ui.Box().Style(s.Width(s.Fill), s.Gap(12), s.Columns(s.RepeatAutoFill(s.Fr(1).Min(200)))).Children(func() {
				for _, id := range group.names {
					a.componentTile(id)
				}
			})
		})
	}
}

// componentTile is a component's live artwork over its name and id, outlined
// while it is selected.
func (a *editorApp) componentTile(id string) {
	p := appPalette()
	selected := a.selected(kindComponent, id)
	tile := components.Button("", components.ButtonGhost).Key(id).Label("Select component "+id).Selected(selected).
		Style(s.Width(s.Fill), s.MinWidth(0), s.Height(s.Auto), s.Padding(0), s.Radius(8), s.TextAlign(s.Start), s.Checked(s.Background(s.Transparent), s.TextColor(p.text)))
	tile.OnClick(func() { a.selectItem(kindComponent, id) })
	// The wider outline takes the place of padding, so the artwork stays put.
	outline := live(func() s.Attr {
		if selected() {
			return s.Of(s.Padding(0), s.BorderWidth(2), s.BorderColor(p.accent))
		}
		return s.Of(s.Padding(1), s.BorderWidth(1), s.BorderColor(p.border))
	})
	tile.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Radius(8), s.Dynamic(outline)).Children(func() {
				a.cataloguePreviewBox("Component preview "+id, componentArtwork(id), fitArtwork).Style(s.Height(110))
			})
			ui.Text(live(func() string {
				if component := a.cv.Doc.Reusable(id); component != nil {
					return component.Name()
				}
				return ""
			})).Style(s.FontSize(13), s.Padding(6, 2, 0), s.SingleLine(true))
			components.Text(id).Style(s.Font(monoFont), s.FontSize(12), s.Padding(0, 2), s.TextColor(p.tertiary), s.SingleLine(true))
		})
	})
}

// componentArtwork is an instance of the component, to preview it.
func componentArtwork(id string) *ble.Node {
	return ble.NewNode("", "ref", map[string]any{"ref": id, "x": 0., "y": 0.})
}

func (a *editorApp) editComponentSource(id string) {
	a.catalogue.view = 1
	a.sidebarTab = "Layers"
	a.cv.showLayers = true
	a.cv.showInspector = true
	if origin := a.cv.Doc.FindLocal(id); origin != nil && a.cv.FindPath(origin.Path()) != nil {
		a.cv.Sel = []string{origin.Path()}
		a.cv.zoomFitSel()
	}
}
