package editor

// icon_picker.go is the inspector's icon chooser: a library choice, a name
// field and a search over the chosen library that shows a capped grid of
// matches.

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/pen"
)

// iconPickerLimit caps the matches drawn, so a broad query stays cheap.
const iconPickerLimit = 48

func (a *editorApp) iconPicker(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	p := appPalette(c)
	library, _ := s.doc.EvalStr(e.Node, "library", s.themeOf(e))
	name, _ := s.doc.EvalStr(e.Node, "icon", s.themeOf(e))
	weight, _ := s.doc.EvalNum(e.Node, "weight", s.themeOf(e))
	lib, known := findIconLibrary(library)

	a.strField(c, e, "icon", "Icon")
	labels := make([]string, len(iconLibraries))
	chosen := ""
	for i, l := range iconLibraries {
		labels[i] = l.label
		if known && l.value == lib.value {
			chosen = l.label
		}
	}
	ui.Select(c.Key("icon-library"), &chosen, labels).Label("Library").OnChange(func() {
		i := slices.Index(labels, chosen)
		s.ws.EditSimple("Set icon library", func(d *pen.Document) { s.setProp(e, "library", iconLibraries[i].value) })
	})
	if lib != nil && lib.value == "phosphor" {
		a.numField(c, e, "weight", "Weight", 100, 700)
	}
	if _, problem := lookupIcon(library, name, weight); problem != "" {
		components.Text(c, "Can't be drawn: "+problem).FontSize(11).TextColor(c.Theme().Warning).Wrap()
	}
	if !known {
		return
	}

	ui.TextInput(c.Key("icon-search"), &a.iconQuery).Placeholder("Search icons…").Label("Search icons")
	if a.iconQuery == "" {
		return
	}
	matches := searchIcons(lib, a.iconQuery, iconPickerLimit)
	if len(matches) == 0 {
		components.Text(c, "No icons match.").FontSize(11).TextColor(p.muted)
		return
	}
	current := canonicalIconName(name)
	ui.Row(c.Key("icon-results")).FillWidth().Wrap().Gap(2).Children(func() {
		for _, match := range matches {
			ref, _ := resolveIcon(lib.value, match, weight)
			button := components.IconButton(c.Key("icon-"+match), ref.svg(), match, components.IconButtonCompact).Size(26, 26)
			if canonicalIconName(match) == current {
				button.Background(p.selected)
			}
			button.OnClick(func() {
				s.ws.EditSimple("Set icon", func(d *pen.Document) { s.setProp(e, "icon", match) })
			})
		}
	})
	if len(matches) == iconPickerLimit {
		components.Text(c, "Narrow the search to see more.").FontSize(11).TextColor(p.muted)
	}
}
