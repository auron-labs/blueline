package editor

// assets_panel.go: the left sidebar's Assets tab: the design system row, the
// Components and Tokens views and their search.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/render"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	mygostyle "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// assetsState is what the person chose in the Assets tab.
type assetsState struct {
	tokens                     bool // the Tokens view shows instead of Components
	componentQuery, tokenQuery string
	toggled                    map[string]bool // sections flipped from how they start
}

// Rows under a section start here, and variants one step further in.
const (
	assetIndent   = 30
	variantIndent = 52
)

func (s *assetsState) open(key string, startsOpen bool) bool { return startsOpen != s.toggled[key] }

func (s *assetsState) flip(key string) {
	if s.toggled == nil {
		s.toggled = map[string]bool{}
	}
	s.toggled[key] = !s.toggled[key]
}

// assetsModel is what the Assets tab derives from the design: computed once
// per change, however many rows read it.
type assetsModel struct {
	a      *editorApp
	groups *ui.Memo[[]componentGroup]
	system *ui.Memo[assetSystem]
}

// assetSystem is the design system whose tokens the tab lists, with its
// tokens filed.
type assetSystem struct {
	owner     *ble.Document
	alias     string
	catalogue tokenCatalogue
}

func (a *editorApp) newAssetsModel() *assetsModel {
	return &assetsModel{
		a:      a,
		groups: ui.NewMemoFunc(func() []componentGroup { revision.Get(); return a.componentGroups() }, nil),
		system: ui.NewMemoFunc(func() assetSystem {
			revision.Get()
			owner, alias := a.tokenSystem()
			sys := assetSystem{owner: owner, alias: alias}
			if owner != nil {
				sys.catalogue = catalogueTokensOf(owner)
			}
			return sys
		}, nil),
	}
}

func (m *assetsModel) componentCount() int {
	n := 0
	for _, g := range m.groups.Get() {
		n += len(g.items)
	}
	return n
}

func (m *assetsModel) tokenCount() int {
	n := m.system.Get().catalogue.count()
	// A design system's own variables are its tokens, already counted.
	if m.a.cv.Doc.DesignSystem() == nil {
		n += len(m.a.cv.Doc.Variables)
	}
	return n
}

// empty tells that the Components view has nothing to show but a way to start.
func (m *assetsModel) empty() bool {
	return !m.a.assetsTab.tokens && m.componentCount() == 0 && !slices.ContainsFunc(m.groups.Get(), func(g componentGroup) bool { return g.library != nil })
}

// assets is the Assets tab.
func (a *editorApp) assets() {
	m := a.newAssetsModel()
	ui.Column().Key("assets").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0)).Children(func() {
		a.assetsSystemRow()
		a.assetsViewSwitch(live(m.componentCount), live(m.tokenCount))
		a.assetsSearchRow()
		ui.Show(live(m.empty), a.assetsEmpty, func() {
			ui.DynamicOn(live(func() bool { return a.assetsTab.tokens }), func(tokens bool) {
				view := "components"
				if tokens {
					view = "tokens"
				}
				ui.ScrollView().Key("assets-"+view).Label("Assets and layers").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.Gap(2), mygostyle.Padding(0, 8, 8)).Children(func() {
					ui.Show(live(func() bool { return len(a.cv.BindingErrors()) > 0 }), func() {
						ui.Text(live(func() string { return strings.Join(a.cv.BindingErrors(), "\n") })).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.Danger), mygostyle.Padding(0, 8))
					})
					if tokens {
						a.assetTokens(m)
					} else {
						a.assetComponents(m)
					}
				})
			})
			a.assetsFooter()
		})
	})
}

// systemFailures are the problems with the design's system to show under its row.
func (a *editorApp) systemFailures() []string {
	failures := []string{a.cv.LibraryError, a.systemError}
	if doc := a.cv.Doc; doc.Blueline != nil {
		if err := doc.LibErrors()[doc.Blueline.DesignSystemAlias]; err != nil {
			failures = append([]string{"System unavailable: " + err.Error()}, failures...)
		}
	}
	return slices.DeleteFunc(failures, func(text string) bool { return text == "" })
}

// assetsSystemRow names the design's system, changes it and holds its actions.
func (a *editorApp) assetsSystemRow() {
	type rowKey struct {
		system                        bool
		title, linked, action, status string
		saved                         bool
		failures                      string
	}
	ui.DynamicOn(live(func() rowKey {
		k := rowKey{linked: "", failures: strings.Join(a.systemFailures(), "\n")}
		k.linked, k.action, k.status, k.saved = a.designSystemStatus()
		if system := a.cv.Doc.DesignSystem(); system != nil {
			k.system, k.title = true, system.Title
		}
		return k
	}), func(k rowKey) {
		p := appPalette()
		status := k.status
		if k.linked == "" {
			status = "None"
		}
		ui.Row().Key("assets-system").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(40), mygostyle.Padding(0, 8, 0, 16), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(1), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(p.border)).Children(func() {
			components.Text("Design system").Style(mygostyle.FontSize(13), mygostyle.TextColor(p.muted), mygostyle.SingleLine(true))
			ui.Spacer().Style(mygostyle.Grow(1))
			name := func(title string, attached bool) {
				ui.Row().Style(mygostyle.MinWidth(0), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					ink := p.muted
					if attached {
						ink = p.text
						ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.Radius(2), mygostyle.Background(p.accent))
					}
					components.Text(title).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500), mygostyle.TextColor(ink), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
					if !k.system {
						components.Icon(lucide.ChevronsUpDown()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
					}
				})
			}
			if k.system {
				name(k.title, true)
			} else {
				picker := components.Button("", components.ButtonGhost).Label(k.action+" design system").Style(mygostyle.Height(28), mygostyle.Padding(0, 6), mygostyle.Radius(6), mygostyle.MinWidth(0)).Disabled(!k.saved).PopoverMenuButton(a.designSystemMenu(k.linked))
				picker.Children(func() { name(status, k.linked != "") })
			}
			more := components.IconButton(lucide.Ellipsis(), "Design system actions", components.IconButtonPlain).Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.Radius(6))
			components.MenuButton(more, a.assetsSystemMenu)
		})
		if !k.system && !k.saved {
			components.Text("Save the design before linking a system.").Style(mygostyle.FontSize(12), mygostyle.TextColor(p.muted), mygostyle.Padding(8, 16, 0))
		}
		for _, text := range a.systemFailures() {
			components.Text(text).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.Danger), mygostyle.Padding(8, 16, 0))
		}
	})
}

// assetsSystemMenu opens or reloads the linked system, starts a design that
// uses it, and adds the starter kit.
func (a *editorApp) assetsSystemMenu(m *components.Menu) {
	linked, title := a.linkedSystem()
	path := linked
	if system := a.cv.Doc.DesignSystem(); system != nil && a.doc != nil {
		path, title = a.doc.Path(), system.Title
	}
	if linked != "" {
		m.Item("Open " + title).OnClick(act(func() { a.openNavigationDocument(linked) }))
	}
	if path != "" {
		project := a.activeProject()
		m.Item("New design with " + title + "…").Disabled(project == nil).OnClick(act(func() {
			a.systemDialog = newDesignUsingSystemDialog(*project, path)
		}))
	}
	m.Separator()
	if linked != "" {
		m.Item("Reload system").OnClick(act(a.reloadDesignSystem))
	}
	m.Separator()
	m.Item("Add starter kit").OnClick(act(a.cv.insertStarterKit))
}

func (a *editorApp) assetsViewSwitch(componentCount, tokenCount func() int) {
	p := appPalette()
	ui.Column().Key("assets-view").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(12, 16, 8)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.Padding(2), mygostyle.Gap(2), mygostyle.Radius(6), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.border)).Children(func() {
			for _, view := range []struct {
				name   string
				count  func() int
				tokens bool
			}{{"Components", componentCount, false}, {"Tokens", tokenCount, true}} {
				chosen := live(func() bool { return a.assetsTab.tokens == view.tokens })
				ui.ButtonBase().Key(view.name).Label(view.name).AccessSelected(chosen).
					Style(mygostyle.Width(0), mygostyle.Grow(1), mygostyle.Height(mygostyle.Fill), mygostyle.Radius(4), mygostyle.Gap(6), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center),
						mygostyle.When(chosen, mygostyle.Background(p.raised))).
					OnClick(func() { a.assetsTab.tokens = view.tokens }).
					Children(func() {
						components.Text(view.name).Style(mygostyle.FontSize(13), mygostyle.FontWeight(400), mygostyle.TextColor(p.muted), mygostyle.SingleLine(true),
							mygostyle.When(chosen, mygostyle.FontWeight(500), mygostyle.TextColor(p.text)))
						assetCaption(func() string { return strconv.Itoa(view.count()) })
					})
			}
		})
	})
}

// assetCaption is the small quiet text of counts and hints.
func assetCaption[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(appPalette().tertiary))
}

// assetsSearchRow filters the view shown; Components also makes a component of
// the selection here.
func (a *editorApp) assetsSearchRow() {
	p := appPalette()
	ui.Row().Key("assets-search").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 16, 8)).Children(func() {
		ui.DynamicOn(live(func() bool { return a.assetsTab.tokens }), func(tokens bool) {
			query, label, key := &a.assetsTab.componentQuery, "Search components", "component-search"
			if tokens {
				query, label, key = &a.assetsTab.tokenQuery, "Search tokens", "token-search"
			}
			text := bound(func() string { return *query }, func(v string) { *query = v })
			components.TextBox(text, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Placeholder(label).Label(label).
				Style(mygostyle.Background(p.raised), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.raised), mygostyle.FocusWithin(mygostyle.BorderColor(p.accent)), mygostyle.Height(28), mygostyle.FontSize(13), mygostyle.Grow(1), mygostyle.MinWidth(0)).
				OnKey(func(k ui.KeyEvent) bool {
					if k.Key != ui.KeyEscape {
						return false
					}
					text.Set("")
					return true
				}).
				Key(key)
			if !tokens {
				components.IconButton(lucide.Plus(), "Create component from selection", components.IconButtonPlain).
					Tooltip("Create component from selection").Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.Radius(6), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.border)).OnClick(a.cv.createComponent)
			}
		})
	})
}

// assetsEmpty is the Components view of a design that has none.
func (a *editorApp) assetsEmpty() {
	p := appPalette()
	ui.Column().Key("assets-empty").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0), mygostyle.Gap(8), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 24, 80)).
		Children(func() {
			ui.Box().Style(mygostyle.Width(40), mygostyle.Height(40), mygostyle.Radius(10), mygostyle.Background(p.raised), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
				components.Icon(lucide.Component()).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(p.muted))
			})
			components.Text("No components yet").Style(mygostyle.FontSize(13), mygostyle.FontWeight(500))
			assetCaption("Select layers on the canvas and press + to turn them into a component, or start from the starter kit.").
				Style(mygostyle.Wrap(true), mygostyle.Width(mygostyle.Fill), mygostyle.TextAlign(mygostyle.Center))
			ui.Box().Style(mygostyle.Width(1), mygostyle.Height(4))
			components.Button("Add starter kit", components.ButtonGhost).Style(mygostyle.Height(28), mygostyle.Padding(0, 16), mygostyle.Radius(6), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.strong)).OnClick(a.cv.insertStarterKit)
			a.vendoredLibraryUses()
		})
}

// assetsFooter says what a click does, or which theme the token values are of.
func (a *editorApp) assetsFooter() {
	p := appPalette()
	// modes are the modes the token values are of, and whether one is light.
	modes := func() (names []string, light bool) {
		_, shown := designTheme(a.cv.Doc)
		for _, axis := range slices.Sorted(maps.Keys(shown)) {
			names = append(names, shown[axis])
			light = light || strings.EqualFold(shown[axis], "light")
		}
		return names, light
	}
	ui.Show(live(func() bool {
		themes, _ := designTheme(a.cv.Doc)
		return !a.assetsTab.tokens || len(themes) > 0
	}), func() {
		ui.Row().Key("assets-footer").Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(36), mygostyle.Padding(4, 16), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(1), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(p.border)).Children(func() {
			ui.Show(live(func() bool { return !a.assetsTab.tokens }), func() {
				components.Icon(lucide.MousePointerClick()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
				assetCaption("Click to place, or drag onto the canvas").Style(mygostyle.SingleLine(true))
			}, func() {
				ui.Show(live(func() bool { _, light := modes(); return light }), func() {
					components.Icon(lucide.Sun()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
				}, func() {
					components.Icon(lucide.Moon()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
				})
				assetCaption(live(func() string {
					names, _ := modes()
					return "Showing " + strings.Join(names, ", ") + " values · change in Properties"
				})).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Wrap(true))
			})
		})
	})
}

// assetSection is a foldable heading and its rows. action, when there is one,
// sits after the heading. A section forced open cannot be folded.
func (a *editorApp) assetSection(key string, icon *ui.SVG, title string, count func() int, startsOpen bool, forceOpen func() bool, action, rows func()) {
	p := appPalette()
	open := live(func() bool { return forceOpen() || a.assetsTab.open(key, startsOpen) })
	ui.Column().Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(2)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.ButtonBase().Label(title).Expanded(open).
				Style(mygostyle.Width(0), mygostyle.Grow(1), mygostyle.Height(32), mygostyle.Padding(0, 8), mygostyle.Radius(6), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Hover(mygostyle.Background(p.raised))).
				OnClick(func() {
					if !forceOpen() {
						a.assetsTab.flip(key)
					}
				}).
				Children(func() {
					components.Icon(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
					components.Text(title).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
					ui.Spacer().Style(mygostyle.Grow(1))
					assetCaption(live(func() string { return strconv.Itoa(count()) }))
					assetChevron(open)
				})
			if action != nil {
				action()
			}
		})
		if rows != nil {
			ui.Show(open, rows)
		}
	})
}

// assetChevron points down while open, else right.
func assetChevron(open func() bool) {
	ui.Show(open, func() {
		components.Icon(lucide.ChevronDown()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(appPalette().tertiary))
	}, func() {
		components.Icon(lucide.ChevronRight()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(appPalette().tertiary))
	})
}

// assetButton is one row under a section.
func assetButton(key, label string, indent float32) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Height(28), mygostyle.Padding(0, 8, 0, indent), mygostyle.Radius(6), mygostyle.Gap(8), mygostyle.Justify(mygostyle.Start), mygostyle.Align(mygostyle.Center), mygostyle.Hover(mygostyle.Background(appPalette().raised)))
}

// componentGroup is a heading of the Components view.
type componentGroup struct {
	key, title string
	icon       func() *ui.SVG
	items      []componentItem
	// alias and library are set for an imported library other than the
	// design system.
	alias   string
	library *ble.Document
}

// componentItem is a component that can be placed; id may be library
// qualified.
type componentItem struct {
	id, name string
}

// componentGroups lists what can be placed: the design system's components by
// group, the design's own, then each other imported library.
func (a *editorApp) componentGroups() []componentGroup {
	doc := a.cv.Doc
	var out []componentGroup
	systemAlias := ""
	if owner, alias := a.tokenSystem(); owner != nil && alias != "" {
		systemAlias = alias
		out = systemComponentGroups("system", alias+":", owner)
	}
	if doc.DesignSystem() != nil {
		out = append(out, systemComponentGroups("own", "", doc)...)
	} else if items := componentItems("", doc.Components()); len(items) > 0 {
		out = append(out, componentGroup{key: "own", title: "This design", icon: lucide.File, items: items})
	}
	for _, alias := range slices.Sorted(maps.Keys(doc.Imports)) {
		lib := doc.Library(alias)
		if lib == nil || alias == systemAlias {
			continue
		}
		out = append(out, componentGroup{
			key: "library:" + alias, title: libraryHeading(alias, lib), icon: lucide.Library,
			items: componentItems(alias+":", lib.Components()), alias: alias, library: lib,
		})
	}
	return out
}

func componentItems(prefix string, nodes []*ble.Node) []componentItem {
	items := make([]componentItem, len(nodes))
	for i, n := range nodes {
		items[i] = componentItem{id: prefix + n.ID, name: n.Label()}
	}
	return items
}

// componentGroupIcons are the icons of the group names the design system
// catalogue commonly uses; other groups get a folder.
var componentGroupIcons = map[string]func() *ui.SVG{
	"agent": lucide.Sparkles, "controls": lucide.ToggleLeft, "editor shell": lucide.AppWindow,
	"inspector": lucide.SlidersHorizontal, "lists": lucide.List, "menus": lucide.Menu,
}

// systemComponentGroups files a design system's components under their
// catalogue groups, by name, with ungrouped ones last.
func systemComponentGroups(source, prefix string, system *ble.Document) []componentGroup {
	byGroup := map[string][]*ble.Node{}
	for _, n := range system.Components() {
		group := system.DesignSystem().Components[n.ID].Group
		byGroup[group] = append(byGroup[group], n)
	}
	names := slices.Sorted(maps.Keys(byGroup))
	if len(names) > 0 && names[0] == "" {
		names = append(names[1:], "")
	}
	out := make([]componentGroup, 0, len(names))
	for _, name := range names {
		title := name
		if title == "" {
			title = "Ungrouped"
		}
		icon := componentGroupIcons[strings.ToLower(name)]
		if icon == nil {
			icon = lucide.Folder
		}
		out = append(out, componentGroup{key: source + ":" + name, title: title, icon: icon, items: componentItems(prefix, byGroup[name])})
	}
	return out
}

// componentFamily is a component and the variants listed under it.
type componentFamily struct {
	componentItem
	variants []componentItem // named by what follows "<component> / "
}

// componentFamilies nests a component named "Button / Primary" under "Button"
// when the group has it. Order follows the items.
func componentFamilies(items []componentItem) []componentFamily {
	names := map[string]bool{}
	for _, item := range items {
		names[item.name] = true
	}
	base := func(name string) (string, string, bool) {
		i := strings.LastIndex(name, " / ")
		if i < 0 || !names[name[:i]] {
			return "", "", false
		}
		return name[:i], name[i+3:], true
	}
	var out []componentFamily
	index := map[string]int{}
	for _, item := range items {
		if _, _, variant := base(item.name); !variant {
			index[item.name] = len(out)
			out = append(out, componentFamily{componentItem: item})
		}
	}
	for _, item := range items {
		if parent, short, variant := base(item.name); variant {
			// A variant of a variant has no row of its own to go under.
			if i, ok := index[parent]; ok {
				out[i].variants = append(out[i].variants, componentItem{id: item.id, name: short})
			} else {
				out = append(out, componentFamily{componentItem: item})
			}
		}
	}
	return out
}

// componentsView is the Components view's groups cut by the search.
type componentsView struct {
	groups         []componentGroup
	matched, total int
	searching      bool
}

func (a *editorApp) componentsView(all []componentGroup) componentsView {
	query := strings.ToLower(strings.TrimSpace(a.assetsTab.componentQuery))
	v := componentsView{searching: query != ""}
	for _, g := range all {
		v.total += len(g.items)
		if v.searching {
			g.items = slices.DeleteFunc(slices.Clone(g.items), func(item componentItem) bool { return !strings.Contains(strings.ToLower(item.name), query) })
			if len(g.items) == 0 {
				continue
			}
		}
		v.matched += len(g.items)
		v.groups = append(v.groups, g)
	}
	return v
}

// assetComponents is the Components view: the groups, filtered by the search.
func (a *editorApp) assetComponents(m *assetsModel) {
	view := ui.NewMemoFunc(func() componentsView { revision.Get(); return a.componentsView(m.groups.Get()) }, nil)
	ui.For(live(func() []string {
		groups := view.Get().groups
		keys := make([]string, 0, len(groups))
		for _, g := range groups {
			keys = append(keys, g.key)
		}
		return keys
	}), func(key string) string { return key }, func(key string) { a.componentGroupSection(view, key) })
	ui.Show(live(func() bool { return view.Get().searching }), func() {
		assetCaption(live(func() string {
			v := view.Get()
			return fmt.Sprintf("%d of %d components match", v.matched, v.total)
		})).Style(mygostyle.Padding(12, 8, 0))
	}, a.vendoredLibraryUses)
}

// componentGroupSection is one group of the Components view, found in view by key.
func (a *editorApp) componentGroupSection(view *ui.Memo[componentsView], key string) {
	group := func() componentGroup {
		for _, g := range view.Get().groups {
			if g.key == key {
				return g
			}
		}
		return componentGroup{}
	}
	searching := func() bool { return view.Get().searching }
	first := group()
	var action func()
	if first.library != nil && first.library.ComponentLibrary() != nil {
		action = func() { a.stopUsingLibraryButton(first.title, first.alias) }
	}
	a.assetSection("components:"+key, first.icon(), first.title, func() int { return len(group().items) }, true, searching, action, func() {
		ui.For(live(func() []componentFamily { return componentFamilies(group().items) }), func(family componentFamily) string { return family.id }, func(family componentFamily) {
			a.componentFamilyRows(family, searching)
		})
	})
	if first.library != nil {
		ui.Show(live(func() bool { return strings.HasPrefix(a.libraryError, first.title+": ") }), func() {
			ui.Text(live(func() string { return a.libraryError })).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.Danger), mygostyle.Padding(0, 8))
		})
	}
}

// componentFamilyRows is a component's row and, while unfolded, its variants'.
func (a *editorApp) componentFamilyRows(family componentFamily, searching func() bool) {
	if len(family.variants) == 0 {
		a.componentRow(family.componentItem, family.name, assetIndent, true, nil)
		return
	}
	key := "variants:" + family.id
	open := live(func() bool { return searching() || a.assetsTab.open(key, true) })
	a.componentRow(family.componentItem, family.name, assetIndent, true, func() {
		// At rest an unfolded row looks like any other.
		ui.ButtonBase().Label(live(func() string {
			if open() {
				return "Hide variants of " + family.name
			}
			return "Show variants of " + family.name
		})).Expanded(open).
			Style(mygostyle.Height(28), mygostyle.Padding(0, 8, 0, 4), mygostyle.Radius(6), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center),
				mygostyle.When(open, mygostyle.Opacity(0)), mygostyle.GroupHover(mygostyle.Opacity(1)), mygostyle.FocusVisible(mygostyle.Opacity(1))).
			OnClick(func() {
				if !searching() {
					a.assetsTab.flip(key)
				}
			}).
			Children(func() {
				ui.Show(live(func() bool { return !open() }), func() {
					assetCaption(variantCount(len(family.variants)))
				})
				assetChevron(open)
			})
	})
	ui.Show(open, func() {
		for _, variant := range family.variants {
			a.componentRow(variant, family.name+" / "+variant.name, variantIndent, false, nil)
		}
	})
}

func variantCount(n int) string {
	if n == 1 {
		return "1 variant"
	}
	return strconv.Itoa(n) + " variants"
}

// componentRow places the component on a click, or where it is dragged to.
// label is its full name; a variant shows only item.name.
func (a *editorApp) componentRow(item componentItem, label string, indent float32, icon bool, trailing func()) {
	p := appPalette()
	ui.Row().Key("component-"+item.id).Group().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.Hover(mygostyle.Background(p.raised))).Children(func() {
		place := ui.ButtonBase().Label(label).Style(mygostyle.Width(0), mygostyle.Grow(1), mygostyle.Height(28), mygostyle.Padding(0, 8, 0, indent), mygostyle.Radius(6), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center))
		place.Children(func() {
			ink := p.muted
			if icon {
				ink = p.text
				components.Icon(lucide.Component()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
			}
			components.Text(item.name).Style(mygostyle.FontSize(13), mygostyle.TextColor(ink), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
			components.Icon(lucide.Plus()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.muted), mygostyle.Opacity(0), mygostyle.GroupHover(mygostyle.Opacity(1)))
		})
		place.Drag("component:" + item.id)
		place.OnClick(func() {
			a.placeComponent(item.id)
		})
		if trailing != nil {
			trailing()
		}
	})
}

// placeComponent puts an instance on the canvas, or into the selected slot
// when the component is the design's own.
func (a *editorApp) placeComponent(id string) {
	s := a.cv
	if !strings.Contains(id, ":") {
		if sel := s.SelectionNodes(); len(sel) == 1 {
			if _, _, ok := s.slotTarget(sel[0]); ok {
				s.insertIntoSlot(id)
				return
			}
		}
	}
	s.insertInstanceID(id, P{100, 100})
}

func (a *editorApp) stopUsingLibraryButton(name, alias string) {
	components.IconButton(lucide.Unplug(), "Stop using "+name, components.IconButtonCompact).
		Tooltip("Remove " + name + " from this design").Style(mygostyle.TextColor(appPalette().tertiary)).OnClick(func() {
		a.libraryError = ""
		if err := a.cv.WS.StopUsingLibrary(a.cv.Doc.ImportPath(alias)); err != nil {
			a.libraryError = name + ": " + err.Error()
		}
	})
}

// libraryHeading names an imported library by its component-library name.
func libraryHeading(alias string, lib *ble.Document) string {
	if meta := lib.ComponentLibrary(); meta != nil {
		return meta.Name
	}
	return "Library · " + alias
}

// vendoredLibraryUses offers the project's library copies that the open
// design does not import yet.
func (a *editorApp) vendoredLibraryUses() {
	ui.For(live(func() []projects.VendoredLibrary {
		project := a.activeProject()
		if project == nil {
			return nil
		}
		a.projectLibs.refresh(*project, false)
		return slices.DeleteFunc(slices.Clone(a.projectLibs.items), func(lib projects.VendoredLibrary) bool {
			return lib.Err != nil || a.cv.Doc.ImportsPath(lib.Path)
		})
	}), func(lib projects.VendoredLibrary) string { return lib.Slug }, func(lib projects.VendoredLibrary) {
		components.Button("Use "+lib.Name, components.ButtonGhost).Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Radius(6), mygostyle.TextColor(appPalette().muted)).Tooltip("Add " + lib.Name + " components to this design").OnClick(func() {
			if _, err := a.cv.WS.UseLibrary(lib.Path); err != nil {
				a.systemError = err.Error()
			}
		})
	})
}

// tokenSystem is the design system whose tokens and components the tab lists,
// and the alias the design imports it as: "" for a system's own design. nil
// when the design has none.
func (a *editorApp) tokenSystem() (*ble.Document, string) {
	doc := a.cv.Doc
	if doc.DesignSystem() != nil {
		return doc, ""
	}
	if doc.Blueline == nil || doc.Blueline.DesignSystemAlias == "" {
		return nil, ""
	}
	alias := doc.Blueline.DesignSystemAlias
	if lib := doc.Library(alias); lib != nil && lib.DesignSystem() != nil {
		return lib, alias
	}
	return nil, ""
}

// tokenCatalogue is a design system's tokens as the Tokens view files them.
type tokenCatalogue struct {
	colours, sizes, styles, others []string
}

func (t tokenCatalogue) count() int {
	return len(t.colours) + len(t.sizes) + len(t.styles) + len(t.others)
}

// catalogueTokensOf sorts a system's tokens. The parts of a text style show as
// that style; a colour named alongside them, such as type.body.color beside
// type.body.size, goes with the other tokens.
func catalogueTokensOf(library *ble.Document) tokenCatalogue {
	system := library.DesignSystem()
	styled, styleParts := map[string]bool{}, map[string]bool{}
	family := func(name string) string { return name[:max(strings.LastIndex(name, "."), 0)] }
	for _, style := range system.TextStyles {
		for _, value := range style.Properties {
			name, ok := ble.VarName(value)
			if !ok {
				continue
			}
			styled[name] = true
			if v := library.Variables[name]; v != nil && v.Type != "color" && family(name) != "" {
				styleParts[family(name)] = true
			}
		}
	}
	out := tokenCatalogue{styles: slices.Sorted(maps.Keys(system.TextStyles))}
	for _, name := range slices.Sorted(maps.Keys(library.Variables)) {
		variable := library.Variables[name]
		if variable == nil || system.Tokens[name].RenamedTo != "" || styled[name] && variable.Type != "color" {
			continue
		}
		switch {
		case variable.Type == "color" && !styleParts[family(name)]:
			out.colours = append(out.colours, name)
		case variable.Type == "number":
			out.sizes = append(out.sizes, name)
		default:
			out.others = append(out.others, name)
		}
	}
	return out
}

// colourGroup splits a colour token's name into the sub-group it is listed
// under, "" for none, and its name there.
func colourGroup(name string) (group, label string) {
	parts := strings.Split(name, ".")
	if len(parts) > 1 && (parts[0] == "color" || parts[0] == "colour") {
		parts = parts[1:]
	}
	label = parts[len(parts)-1]
	head := []rune(strings.Join(parts[:len(parts)-1], " "))
	if len(head) > 0 {
		head[0] = unicode.ToUpper(head[0])
	}
	return string(head), label
}

// assetTokens is the Tokens view: the system's tokens and the design's own
// variables, filtered by the search.
func (a *editorApp) assetTokens(m *assetsModel) {
	searching := live(a.tokenSearching)
	type systemKey struct {
		owner *ble.Document
		alias string
	}
	ui.DynamicOn(live(func() systemKey { sys := m.system.Get(); return systemKey{sys.owner, sys.alias} }), func(k systemKey) {
		if k.owner == nil {
			return
		}
		a.systemApplyAssets(k.alias, k.owner, m)
		ui.Show(live(func() bool { return !a.tokenSearching() }), func() {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.NoShrink(true), mygostyle.Background(appPalette().border))
		})
	})
	a.variables()
	ui.Show(searching, func() {
		assetCaption(live(func() string {
			matched := 0
			if sys := m.system.Get(); sys.owner != nil {
				matched = a.matchingTokens(sys.catalogue).count()
			}
			if a.cv.Doc.DesignSystem() == nil {
				matched += len(a.matchingNames(slices.Collect(maps.Keys(a.cv.Doc.Variables))))
			}
			return fmt.Sprintf("%d of %d tokens match", matched, m.tokenCount())
		})).Style(mygostyle.Padding(12, 8, 0))
	})
}

func (a *editorApp) tokenSearching() bool { return strings.TrimSpace(a.assetsTab.tokenQuery) != "" }

func (a *editorApp) matchingNames(names []string) []string {
	query := strings.ToLower(strings.TrimSpace(a.assetsTab.tokenQuery))
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !strings.Contains(strings.ToLower(name), query) })
}

func (a *editorApp) matchingTokens(t tokenCatalogue) tokenCatalogue {
	return tokenCatalogue{a.matchingNames(t.colours), a.matchingNames(t.sizes), a.matchingNames(t.styles), a.matchingNames(t.others)}
}

// systemApplyAssets lists a system's tokens with their values in the design's
// theme. A colour or a text style applies to the selection on a click.
func (a *editorApp) systemApplyAssets(alias string, library *ble.Document, m *assetsModel) {
	s := a.cv
	p := appPalette()
	prefix := ""
	if alias != "" {
		prefix = alias + ":"
	}
	searching := live(a.tokenSearching)
	shown := ui.NewMemoFunc(func() tokenCatalogue { return a.matchingTokens(m.system.Get().catalogue) }, nil)
	selection := func() (paint, text bool) {
		for _, e := range s.SelectionNodes() {
			paint = paint || supportsPaint(e)
			text = text || e.Node.Type == "text"
		}
		return paint, text
	}
	value := func(name string) string {
		v, err := s.Doc.Eval("$"+prefix+name, s.Doc.DefaultTheme())
		if err != nil {
			return err.Error()
		}
		return tokenString(v)
	}
	liveValue := func(name string) func() string { return live(func() string { return value(name) }) }
	identity := func(name string) string { return name }
	colourRow := func(name, label string) {
		reference := "$" + prefix + name
		apply := func(property string) {
			if paint, _ := selection(); !paint {
				s.Status = "Select a layer to apply a colour."
				return
			}
			a.showError(s.applyToken(property, reference))
		}
		row := assetTokenRow("system-token-"+reference, "Apply fill "+name, func() { tokenSwatch(liveValue(name), 14, 4) }, label, liveValue(name))
		row.ContextMenu(func(m *ui.Menu) {
			m.Item("Apply as fill").OnClick(act(func() { apply("fill") }))
			m.Item("Apply as stroke").OnClick(act(func() { apply("stroke") }))
		})
		row.OnClick(func() { apply("fill") })
	}
	plainRow := func(name string, icon *ui.SVG) {
		row := ui.Row().Key("system-token-$"+prefix+name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.Padding(0, 8, 0, assetIndent), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center))
		tokenRowContent(row, func() {
			components.Icon(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
		}, name, liveValue(name))
	}
	has := func(names func(tokenCatalogue) []string) func() bool {
		return live(func() bool { return len(names(shown.Get())) > 0 })
	}
	count := func(names func(tokenCatalogue) []string) func() int {
		return live(func() int { return len(names(shown.Get())) })
	}
	list := func(names func(tokenCatalogue) []string) func() []string {
		return live(func() []string { return names(shown.Get()) })
	}
	colours := func(t tokenCatalogue) []string { return t.colours }
	sizes := func(t tokenCatalogue) []string { return t.sizes }
	styles := func(t tokenCatalogue) []string { return t.styles }
	others := func(t tokenCatalogue) []string { return t.others }

	ui.Show(has(colours), func() {
		a.assetSection("tokens:colours", lucide.Palette(), "Colours", count(colours), true, searching, nil, func() {
			byGroup := func() map[string][]string {
				groups := map[string][]string{}
				for _, name := range shown.Get().colours {
					group, _ := colourGroup(name)
					groups[group] = append(groups[group], name)
				}
				return groups
			}
			ui.For(live(func() []string { return slices.Sorted(maps.Keys(byGroup())) }), identity, func(group string) {
				names := live(func() []string { return byGroup()[group] })
				rows := func() {
					ui.For(names, identity, func(name string) {
						_, label := colourGroup(name)
						colourRow(name, label)
					})
				}
				if group == "" {
					rows()
					return
				}
				values := live(func() []string {
					list := names()
					out := make([]string, 0, len(list))
					for _, name := range list {
						out = append(out, value(name))
					}
					return out
				})
				a.colourSubgroup(group, values, searching, rows)
			})
		})
	})
	ui.Show(has(sizes), func() {
		a.assetSection("tokens:sizes", lucide.Ruler(), "Spacing and radius", count(sizes), false, searching, nil, func() {
			ui.For(list(sizes), identity, func(name string) {
				icon := lucide.MoveHorizontal
				if strings.Contains(strings.ToLower(name), "radius") {
					icon = lucide.SquareRoundCorner
				}
				plainRow(name, icon())
			})
		})
	})
	ui.Show(has(styles), func() {
		a.assetSection("tokens:styles", lucide.Type(), "Text styles", count(styles), false, searching, nil, func() {
			ui.For(list(styles), identity, func(name string) {
				summary := live(func() string { return a.textStyleSummary(alias, library.DesignSystem().TextStyles[name]) })
				row := assetTokenRow("apply-style-"+name, "Apply text style "+name, func() {
					components.Icon(lucide.Type()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.tertiary))
				}, name, summary)
				row.OnClick(func() {
					if _, text := selection(); !text {
						s.Status = "Select a text layer to apply a text style."
						return
					}
					a.showError(s.applyTextStyle(alias, name))
				})
			})
		})
	})
	ui.Show(has(others), func() {
		a.assetSection("tokens:others", lucide.Hash(), "Other tokens", count(others), false, searching, nil, func() {
			ui.For(list(others), identity, func(name string) {
				if v := library.Variables[name]; v != nil && v.Type == "color" {
					colourRow(name, name)
					return
				}
				plainRow(name, lucide.Hash())
			})
		})
	})
}

// colourSubgroup is a foldable run of colours, previewing them while folded or
// not.
func (a *editorApp) colourSubgroup(group string, values func() []string, forceOpen func() bool, rows func()) {
	key := "tokens:colours:" + group
	open := live(func() bool { return forceOpen() || a.assetsTab.open(key, false) })
	assetButton(key, group, 8).Expanded(open).
		OnClick(func() {
			if !forceOpen() {
				a.assetsTab.flip(key)
			}
		}).
		Children(func() {
			assetChevron(open)
			components.Text(group).Style(mygostyle.FontSize(13), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
			ui.Spacer().Style(mygostyle.Grow(1))
			ui.Row().Style(mygostyle.Gap(2)).Children(func() {
				// Enough for a palette; a longer run would push the name out.
				ui.For(live(func() []int {
					previews := make([]int, min(len(values()), 10))
					for i := range previews {
						previews[i] = i
					}
					return previews
				}), func(i int) int { return i }, func(i int) {
					tokenSwatch(func() string {
						if v := values(); i < len(v) {
							return v[i]
						}
						return ""
					}, 10, 2)
				})
			})
			assetCaption(live(func() string { return strconv.Itoa(len(values())) })).Style(mygostyle.Width(16), mygostyle.TextAlign(mygostyle.End))
		})
	ui.Show(open, rows)
}

func tokenSwatch(value func() string, size, radius float32) {
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(radius), mygostyle.BorderWidth(1), mygostyle.BorderColor(appPalette().strong),
		mygostyle.Background(func() mygostyle.Color {
			colour, _ := render.ParseColor(value())
			return colour
		}))
}

// assetTokenRow is a token that does something when clicked.
func assetTokenRow(key, label string, leading func(), name string, value func() string) ui.Element {
	row := assetButton(key, label, assetIndent)
	tokenRowContent(row, leading, name, value)
	return row
}

// tokenRowContent fills a token's row: its preview, name and value.
func tokenRowContent(row ui.Element, leading func(), name string, value func() string) {
	row.Children(func() {
		leading()
		components.Text(name).Style(mygostyle.FontSize(13), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
		ui.Text(value).Style(mygostyle.Font(monoFont), mygostyle.FontSize(12), mygostyle.TextColor(appPalette().muted), mygostyle.MaxWidth(150), mygostyle.SingleLine(true))
	})
}

// variables is the section of values only this design uses, edited in place.
func (a *editorApp) variables() {
	s := a.cv
	p := appPalette()
	searching := live(a.tokenSearching)
	names := live(func() []string { return a.matchingNames(slices.Sorted(maps.Keys(s.Doc.Variables))) })
	ui.Show(live(func() bool { return !a.tokenSearching() || len(names()) > 0 }), func() {
		// A design system's variables are the tokens listed above it.
		a.assetSection("tokens:variables", lucide.Variable(), "This design's variables", live(func() int { return len(names()) }), s.Doc.DesignSystem() == nil, searching, nil, func() {
			ui.Show(live(func() bool { return len(s.Doc.Variables) == 0 }), func() {
				assetCaption("Values only this design uses. None yet.").Style(mygostyle.Wrap(true), mygostyle.Padding(0, 8, 4, assetIndent))
			})
			ui.DynamicOn(live(func() string { _, theme := designTheme(s.Doc); return fmt.Sprint(theme) }), func(string) {
				_, theme := designTheme(s.Doc)
				ui.For(names, func(name string) string { return name }, func(name string) {
					ui.Column().Key("asset-variable-"+name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Padding(8), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.border), mygostyle.Radius(6)).Children(func() {
						a.tokenNameField(name)
						a.tokenValueField(name, theme, true)
						ui.Row().Style(mygostyle.Gap(6)).Children(func() {
							components.Button("Duplicate", components.ButtonGhost).Label("Duplicate token " + name).OnClick(func() {
								_ = s.WS.EditSimple("Duplicate variable", func(d *ble.Document) { d.DuplicateVariable(name) })
							})
							components.Button("Delete", components.ButtonGhost).Label("Delete token " + name).OnClick(func() {
								_ = s.WS.EditSimple("Delete variable", func(d *ble.Document) { d.DeleteVariable(name) })
							})
						})
					})
				})
			})
			ui.Show(live(func() bool { return !a.tokenSearching() }), func() {
				add := assetButton("add-variable", "Add variable", assetIndent)
				add.Children(func() {
					components.Icon(lucide.Plus()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.muted))
					components.Text("Add variable").Style(mygostyle.FontSize(13), mygostyle.TextColor(p.muted))
				})
				components.MenuButton(add, func(m *components.Menu) {
					for _, kind := range ble.VariableTypes {
						m.Item(strings.ToUpper(kind[:1]) + kind[1:]).OnClick(act(func() {
							_ = s.WS.EditSimple("Add variable", func(d *ble.Document) {
								d.AddVariable(kind, map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}[kind])
							})
						}))
					}
				})
			})
		})
	})
}
