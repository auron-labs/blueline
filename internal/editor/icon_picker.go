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

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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

func (a *editorApp) iconPicker(e *ble.Expanded) {
	s := a.cv
	p := appPalette()
	source := func() (library, name string) {
		cur := a.fresh(e)
		library, _ = s.Doc.EvalStr(cur.Node, "library", s.Doc.ThemeAt(cur))
		name, _ = s.Doc.EvalStr(cur.Node, "icon", s.Doc.ThemeAt(cur))
		if library == "" {
			library = icons.DefaultLibrary
		}
		return library, name
	}
	problem := func() string {
		_, issue := icons.Lookup(source())
		return issue
	}

	a.strField(e, "icon", "Icon")
	a.strField(e, "library", "Icon set")
	ui.Show(live(func() bool { return problem() != "" }), func() {
		ui.Text(live(func() string { return "Can't be drawn: " + problem() })).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
	})

	query := bound(func() string { return a.iconQuery }, func(v string) { a.iconQuery = v })
	ui.TextInput(query).Placeholder("Search icons…").Key("icon-search").Label("Search icons")
	ui.Watch(live(func() string { library, _ := source(); return library + ":" + a.iconQuery }), func(key, _ string) {
		if library, _ := source(); a.iconQuery != "" && a.iconSearch.key != key {
			a.searchIcons(library, a.iconQuery)
		}
	})

	type resultsKey struct {
		library string
		status  string
		query   bool
	}
	ui.DynamicOn(live(func() resultsKey {
		library, _ := source()
		k := resultsKey{library: library, query: a.iconQuery != ""}
		switch {
		case !k.query:
		case a.iconSearch.pending:
			k.status = "pending"
		case a.iconSearch.err != nil:
			k.status = "error"
		case len(a.iconSearch.names) == 0:
			k.status = "empty"
		default:
			k.status = "results"
		}
		return k
	}), func(k resultsKey) {
		switch k.status {
		case "":
		case "pending":
			components.Text("Searching…").Style(style.FontSize(11), style.TextColor(p.muted))
		case "error":
			ui.Text(live(func() string { return "Search failed: " + a.iconSearch.err.Error() })).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
		case "empty":
			components.Text("No icons match.").Style(style.FontSize(11), style.TextColor(p.muted))
		default:
			ui.Row().Key("icon-results").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(2)).Children(func() {
				ui.For(live(func() []string { return a.iconSearch.names }), func(match string) string { return match }, func(match string) {
					svg, _ := icons.Lookup(k.library, match)
					components.IconButton(svg, match, components.IconButtonCompact).
						OnClick(func() {
							a.showError(s.editProps("Set icon", e, func() { s.setProp(e, "icon", match) }))
						}).
						Style(style.Width(26), style.Height(26), style.When(live(func() bool { _, name := source(); return name == match }), style.Background(p.selected))).
						Key("icon-" + match)
				})
			})
			ui.Show(live(func() bool { return len(a.iconSearch.names) == iconPickerLimit }), func() {
				components.Text("Narrow the search to see more.").Style(style.FontSize(11), style.TextColor(p.muted))
			})
		}
	})
}

// searchIcons searches the set off the UI thread, then loads the matches'
// artwork. A result arriving after the query changed is dropped.
func (a *editorApp) searchIcons(library, query string) {
	key := library + ":" + query
	a.iconSearch = iconSearch{key: key, pending: true}
	changed()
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
