package editor

// icon_picker.go is the inspector's icon chooser: the icon set and name
// fields and a search of the set on Iconify that shows a capped grid of
// matches.

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"blueline/internal/session"
	"context"
	"time"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
)

// iconPickerLimit caps the matches drawn, so a broad query stays cheap.
const iconPickerLimit = 48

// iconSearch is the picker's latest search; key is the set and query it is for.
type iconSearch struct {
	key     string
	pending bool
	names   []string
	err     error
}

func (a *editorApp) iconPicker(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	p := appPalette(c)
	library, _ := s.Doc.EvalStr(e.Node, "library", s.Doc.ThemeAt(e))
	name, _ := s.Doc.EvalStr(e.Node, "icon", s.Doc.ThemeAt(e))
	if library == "" {
		library = icons.DefaultLibrary
	}

	a.strField(c, e, "icon", "Icon")
	a.strField(c, e, "library", "Icon set")
	if _, problem := icons.Lookup(library, name); problem != "" {
		components.Text(c, "Can't be drawn: "+problem).FontSize(11).TextColor(c.Theme().Warning).Wrap()
	}

	ui.TextInput(c.Key("icon-search"), &a.iconQuery).Placeholder("Search icons…").Label("Search icons")
	if a.iconQuery == "" {
		return
	}
	if key := library + ":" + a.iconQuery; a.iconSearch.key != key {
		a.searchIcons(library, a.iconQuery)
	}
	switch {
	case a.iconSearch.pending:
		components.Text(c, "Searching…").FontSize(11).TextColor(p.muted)
		return
	case a.iconSearch.err != nil:
		components.Text(c, "Search failed: "+a.iconSearch.err.Error()).FontSize(11).TextColor(c.Theme().Warning).Wrap()
		return
	case len(a.iconSearch.names) == 0:
		components.Text(c, "No icons match.").FontSize(11).TextColor(p.muted)
		return
	}
	ui.Row(c.Key("icon-results")).FillWidth().Wrap().Gap(2).Children(func() {
		for _, match := range a.iconSearch.names {
			svg, _ := icons.Lookup(library, match)
			button := components.IconButton(c.Key("icon-"+match), svg, match, components.IconButtonCompact).Size(26, 26)
			if match == name {
				button.Background(p.selected)
			}
			button.OnClick(func() {
				a.showError(s.editProps("Set icon", e, func() { s.setProp(e, "icon", match) }))
			})
		}
	})
	if len(a.iconSearch.names) == iconPickerLimit {
		components.Text(c, "Narrow the search to see more.").FontSize(11).TextColor(p.muted)
	}
}

// searchIcons searches the set off the UI thread, then loads the matches'
// artwork. A result arriving after the query changed is dropped.
func (a *editorApp) searchIcons(library, query string) {
	key := library + ":" + query
	a.iconSearch = iconSearch{key: key, pending: true}
	cv := a.cv
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.searchIcons", "editor")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		names, err := session.SearchIconify(ctx, library, query, iconPickerLimit)
		cv.runOnMain(func() {
			if a.iconSearch.key != key {
				return
			}
			a.iconSearch = iconSearch{key: key, names: names, err: err}
			full := make([]string, len(names))
			for i, n := range names {
				full[i] = library + ":" + n
			}
			fetch, arrived := cv.IconifyNamesLoad(full)
			if fetch == nil {
				return
			}
			go func() {
				defer errorreport.RecoverAndRepanicWithTags("editorApp.searchIcons", "editor")
				fetch()
				cv.runOnMain(arrived)
			}()
		})
	}()
}
