package editor

// icon_picker.go is the inspector's icon chooser: a library choice, a name
// field and a search over the chosen library that shows a capped grid of
// matches.

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"slices"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
)

// iconPickerLimit caps the matches drawn, so a broad query stays cheap.
const iconPickerLimit = 48

func (a *editorApp) iconPicker(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	p := appPalette(c)
	library, _ := s.Doc.EvalStr(e.Node, "library", s.Doc.ThemeAt(e))
	name, _ := s.Doc.EvalStr(e.Node, "icon", s.Doc.ThemeAt(e))
	weight, _ := s.Doc.EvalNum(e.Node, "weight", s.Doc.ThemeAt(e))
	lib, known := icons.FindLibrary(library)

	a.strField(c, e, "icon", "Icon")
	labels := make([]string, len(icons.Libraries))
	chosen := ""
	for i, l := range icons.Libraries {
		labels[i] = l.Label
		if known && l.Value == lib.Value {
			chosen = l.Label
		}
	}
	ui.Select(c.Key("icon-library"), &chosen, labels).Label("Library").OnChange(func() {
		i := slices.Index(labels, chosen)
		a.showError(s.editProps("Set icon library", e, func() { s.setProp(e, "library", icons.Libraries[i].Value) }))
	})
	if lib != nil && lib.Value == "phosphor" {
		fieldRow(c, func() { a.numField(c, e, "weight", "Weight", 100, 700) })
	}
	if _, problem := icons.Lookup(library, name, weight); problem != "" {
		components.Text(c, "Can't be drawn: "+problem).FontSize(11).TextColor(c.Theme().Warning).Wrap()
	}
	if !known {
		return
	}
	if icons.IsIconifyLibrary(lib.Value) {
		components.Text(c, "Iconify icons use the public prefix:name form, such as mdi:home. Blueline loads them on demand; there is no Iconify search here yet.").FontSize(11).TextColor(p.muted).Wrap()
		return
	}

	ui.TextInput(c.Key("icon-search"), &a.iconQuery).Placeholder("Search icons…").Label("Search icons")
	if a.iconQuery == "" {
		return
	}
	matches := icons.Search(lib, a.iconQuery, iconPickerLimit)
	if len(matches) == 0 {
		components.Text(c, "No icons match.").FontSize(11).TextColor(p.muted)
		return
	}
	current := icons.Canonical(name)
	ui.Row(c.Key("icon-results")).FillWidth().Wrap().Gap(2).Children(func() {
		for _, match := range matches {
			ref, _ := icons.Resolve(lib.Value, match, weight)
			button := components.IconButton(c.Key("icon-"+match), ref.SVG(), match, components.IconButtonCompact).Size(26, 26)
			if icons.Canonical(match) == current {
				button.Background(p.selected)
			}
			button.OnClick(func() {
				a.showError(s.editProps("Set icon", e, func() { s.setProp(e, "icon", match) }))
			})
		}
	})
	if len(matches) == iconPickerLimit {
		components.Text(c, "Narrow the search to see more.").FontSize(11).TextColor(p.muted)
	}
}
