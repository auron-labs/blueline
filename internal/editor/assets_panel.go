package editor

// assets_panel.go: the left sidebar's Assets tab: the design system row, the
// Components and Tokens views and their search.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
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

// assets is the Assets tab.
func (a *editorApp) assets(c *ui.Context) {
	groups := a.componentGroups()
	owner, alias := a.tokenSystem()
	var catalogue tokenCatalogue
	if owner != nil {
		catalogue = catalogueTokensOf(owner)
	}
	componentCount := 0
	for _, g := range groups {
		componentCount += len(g.items)
	}
	tokenCount := catalogue.count()
	// A design system's own variables are its tokens, already counted.
	if a.cv.Doc.DesignSystem() == nil {
		tokenCount += len(a.cv.Doc.Variables)
	}
	empty := !a.assetsTab.tokens && componentCount == 0 && !slices.ContainsFunc(groups, func(g componentGroup) bool { return g.library != nil })

	ui.Column(c.Key("assets")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		a.assetsSystemRow(c)
		a.assetsViewSwitch(c, componentCount, tokenCount)
		a.assetsSearchRow(c)
		if empty {
			a.assetsEmpty(c)
			return
		}
		view := "components"
		if a.assetsTab.tokens {
			view = "tokens"
		}
		ui.Scroll(c.Key("assets-"+view)).Label("Assets and layers").Grow(1).FillWidth().Padding(0, 8, 8).Gap(2).Children(func() {
			if missing := a.cv.BindingErrors(); len(missing) > 0 {
				components.Text(c, strings.Join(missing, "\n")).Wrap().FontSize(12).TextColor(c.Theme().Danger).Padding(0, 8)
			}
			if a.assetsTab.tokens {
				a.assetTokens(c, owner, alias, tokenCount)
			} else {
				a.assetComponents(c, groups, componentCount)
			}
		})
		a.assetsFooter(c)
	})
}

// assetsSystemRow names the design's system, changes it and holds its actions.
func (a *editorApp) assetsSystemRow(c *ui.Context) {
	p := appPalette(c)
	system := a.cv.Doc.DesignSystem()
	linked, action, status, saved := a.designSystemStatus()
	if linked == "" {
		status = "None"
	}
	ui.Row(c.Key("assets-system")).FillWidth().Height(40).Padding(0, 8, 0, 16).Gap(6).AlignItems(ui.Center).
		Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		components.Text(c, "Design system").FontSize(13).TextColor(p.muted).SingleLine()
		ui.Spacer(c).Grow(1)
		name := func(title string, attached bool) {
			ui.Row(c).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ink := p.muted
				if attached {
					ink = p.text
					ui.Box(c).Size(8, 8).Radius(2).Background(p.accent)
				}
				components.Text(c, title).FontSize(13).FontWeight(500).TextColor(ink).MinWidth(0).SingleLine()
				if system == nil {
					components.Icon(c, lucide.ChevronsUpDown()).Size(14, 14).TextColor(p.tertiary)
				}
			})
		}
		if system != nil {
			name(system.Title, true)
		} else {
			picker := components.Button(c, "", components.ButtonGhost).Label(action+" design system").Height(28).Padding(0, 6).Radius(6).
				MinWidth(0).Disabled(!saved).PopoverMenuButton(a.designSystemMenu(linked))
			picker.Children(func() { name(status, linked != "") })
		}
		more := components.IconButton(c, lucide.Ellipsis(), "Design system actions", components.IconButtonPlain).Size(28, 28).Radius(6)
		components.MenuButton(c, more, a.assetsSystemMenu)
	})
	if system == nil && !saved {
		components.Text(c, "Save the design before linking a system.").Wrap().FontSize(12).TextColor(p.muted).Padding(8, 16, 0)
	}
	failures := []string{a.cv.LibraryError, a.systemError}
	if doc := a.cv.Doc; doc.Blueline != nil {
		if err := doc.LibErrors()[doc.Blueline.DesignSystemAlias]; err != nil {
			failures = append([]string{"System unavailable: " + err.Error()}, failures...)
		}
	}
	for _, text := range failures {
		if text != "" {
			components.Text(c, text).Wrap().FontSize(12).TextColor(c.Theme().Danger).Padding(8, 16, 0)
		}
	}
}

// assetsSystemMenu opens or reloads the linked system, starts a design that
// uses it, and adds the starter kit.
func (a *editorApp) assetsSystemMenu(m *components.Menu) {
	linked, title := a.linkedSystem()
	path := linked
	if system := a.cv.Doc.DesignSystem(); system != nil && a.doc != nil {
		path, title = a.doc.Path(), system.Title
	}
	if linked != "" && m.Item("Open "+title).Chosen() {
		a.openNavigationDocument(linked)
	}
	if path != "" {
		project := a.activeProject()
		if m.Item("New design with " + title + "…").Disabled(project == nil).Chosen() {
			a.systemDialog = newDesignUsingSystemDialog(*project, path)
		}
	}
	m.Separator()
	if linked != "" && m.Item("Reload system").Chosen() {
		a.reloadDesignSystem()
	}
	m.Separator()
	if m.Item("Add starter kit").Chosen() {
		a.cv.insertStarterKit()
	}
}

func (a *editorApp) assetsViewSwitch(c *ui.Context, componentCount, tokenCount int) {
	p := appPalette(c)
	ui.Column(c.Key("assets-view")).FillWidth().Padding(12, 16, 8).Children(func() {
		ui.Row(c).FillWidth().Height(32).Padding(2).Gap(2).Radius(6).Border(1, p.border).Children(func() {
			for _, view := range []struct {
				name   string
				count  int
				tokens bool
			}{{"Components", componentCount, false}, {"Tokens", tokenCount, true}} {
				chosen := a.assetsTab.tokens == view.tokens
				ink, weight := p.muted, 400
				button := ui.ButtonBase(c.Key(view.name)).Label(view.name).Selected(chosen).Width(0).Grow(1).FillHeight().
					Radius(4).Gap(6).Justify(ui.Center).AlignItems(ui.Center)
				if chosen {
					ink, weight = p.text, 500
					button.Background(p.raised)
				}
				button.Children(func() {
					components.Text(c, view.name).FontSize(13).FontWeight(weight).TextColor(ink).SingleLine()
					assetCaption(c, strconv.Itoa(view.count))
				})
				if button.Clicked() {
					a.assetsTab.tokens = view.tokens
				}
			}
		})
	})
}

// assetCaption is the small quiet text of counts and hints.
func assetCaption(c *ui.Context, text string) ui.Element {
	return components.Text(c, text).FontSize(12).FontWeight(500).TextColor(appPalette(c).tertiary)
}

// assetsSearchRow filters the view shown; Components also makes a component of
// the selection here.
func (a *editorApp) assetsSearchRow(c *ui.Context) {
	p := appPalette(c)
	query, label, key := &a.assetsTab.componentQuery, "Search components", "component-search"
	if a.assetsTab.tokens {
		query, label, key = &a.assetsTab.tokenQuery, "Search tokens", "token-search"
	}
	ui.Row(c.Key("assets-search")).FillWidth().Padding(0, 16, 8).Gap(8).AlignItems(ui.Center).Children(func() {
		search := components.TextBox(c.Key(key), query, components.TextBoxOptions{LeadingIcon: lucide.Search()})
		border := p.raised
		if search.Focused() {
			border = p.accent
		}
		search.Background(p.raised).Border(1, border).Height(28).FontSize(13).Grow(1).MinWidth(0).Placeholder(label).Label(label).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				k.SetText("")
				return true
			})
		if !a.assetsTab.tokens {
			components.IconButton(c, lucide.Plus(), "Create component from selection", components.IconButtonPlain).
				Tooltip("Create component from selection").Size(28, 28).Radius(6).Border(1, p.border).OnClick(a.cv.createComponent)
		}
	})
}

// assetsEmpty is the Components view of a design that has none.
func (a *editorApp) assetsEmpty(c *ui.Context) {
	p := appPalette(c)
	ui.Column(c.Key("assets-empty")).Grow(1).FillWidth().MinHeight(0).Padding(0, 24, 80).Gap(8).
		Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(40, 40).Radius(10).Background(p.raised).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.Component()).Size(18, 18).TextColor(p.muted)
		})
		components.Text(c, "No components yet").FontSize(13).FontWeight(500)
		assetCaption(c, "Select layers on the canvas and press + to turn them into a component, or start from the starter kit.").
			Wrap().FillWidth().TextAlign(ui.Center)
		ui.Box(c).Size(1, 4)
		components.Button(c, "Add starter kit", components.ButtonGhost).Height(28).Padding(0, 16).Radius(6).
			Border(1, p.strong).OnClick(a.cv.insertStarterKit)
		a.vendoredLibraryUses(c)
	})
}

// assetsFooter says what a click does, or which theme the token values are of.
func (a *editorApp) assetsFooter(c *ui.Context) {
	p := appPalette(c)
	s := a.cv
	themes := s.Doc.AvailableThemes()
	axes := slices.DeleteFunc(slices.Sorted(maps.Keys(themes)), func(axis string) bool { return len(themes[axis]) == 0 })
	if a.assetsTab.tokens && len(axes) == 0 {
		return
	}
	ui.Row(c.Key("assets-footer")).FillWidth().MinHeight(36).Padding(4, 16).Gap(6).AlignItems(ui.Center).Wrap().
		Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
		if !a.assetsTab.tokens {
			components.Icon(c, lucide.MousePointerClick()).Size(14, 14).TextColor(p.tertiary)
			assetCaption(c, "Click to place, or drag onto the canvas").SingleLine()
			return
		}
		icon := lucide.Moon
		current := s.Doc.DefaultTheme()
		if slices.ContainsFunc(axes, func(axis string) bool { return strings.EqualFold(current[axis], "light") }) {
			icon = lucide.Sun
		}
		components.Icon(c, icon()).Size(14, 14).TextColor(p.tertiary)
		assetCaption(c, "Showing")
		for _, axis := range axes {
			selected := current[axis]
			if selected == "" {
				selected = themes[axis][0]
			}
			ui.Row(c.Key("assets-theme-" + axis)).Children(func() {
				a.catalogueSelect(c, "Canvas theme "+axis, selected, themes[axis], func(value string) {
					if s.Doc.ThemeOverride == nil {
						s.Doc.ThemeOverride = ble.Theme{}
					}
					s.Doc.ThemeOverride[axis] = value
					s.InvalidateLayout()
				})
			})
		}
		assetCaption(c, "values")
	})
}

// assetSection is a foldable heading and its rows. action, when there is one,
// sits after the heading.
func (a *editorApp) assetSection(c *ui.Context, key string, icon *ui.SVG, title string, count int, startsOpen, forceOpen bool, action, rows func()) {
	p := appPalette(c)
	open := forceOpen || a.assetsTab.open(key, startsOpen)
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column(c.Key(key)).FillWidth().Gap(2).Children(func() {
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			head := ui.ButtonBase(c).Label(title).Expanded(open).Width(0).Grow(1).Height(32).Padding(0, 8).Radius(6).Gap(8).AlignItems(ui.Center)
			if head.Hovered() {
				head.Background(p.raised)
			}
			head.Children(func() {
				components.Icon(c, icon).Size(14, 14).TextColor(p.tertiary)
				components.Text(c, title).FontSize(13).FontWeight(500).MinWidth(0).SingleLine()
				ui.Spacer(c).Grow(1)
				assetCaption(c, strconv.Itoa(count))
				components.Icon(c, chevron).Size(14, 14).TextColor(p.tertiary)
			})
			if head.Clicked() && !forceOpen {
				a.assetsTab.flip(key)
			}
			if action != nil {
				action()
			}
		})
		if open && rows != nil {
			rows()
		}
	})
}

// assetButton is one row under a section.
func assetButton(c *ui.Context, key, label string, indent float32) ui.Element {
	row := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().MinWidth(0).Height(28).Padding(0, 8, 0, indent).Radius(6).Gap(8).Justify(ui.Start).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(appPalette(c).raised)
	}
	return row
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

// assetComponents is the Components view: the groups, filtered by the search.
func (a *editorApp) assetComponents(c *ui.Context, groups []componentGroup, total int) {
	query := strings.ToLower(strings.TrimSpace(a.assetsTab.componentQuery))
	searching := query != ""
	matched := 0
	for _, g := range groups {
		items := g.items
		if searching {
			items = slices.DeleteFunc(slices.Clone(items), func(item componentItem) bool { return !strings.Contains(strings.ToLower(item.name), query) })
			if len(items) == 0 {
				continue
			}
		}
		matched += len(items)
		var action func()
		if g.library != nil && g.library.ComponentLibrary() != nil {
			action = func() { a.stopUsingLibraryButton(c, g.title, g.alias) }
		}
		a.assetSection(c, "components:"+g.key, g.icon(), g.title, len(items), true, searching, action, func() {
			for _, family := range componentFamilies(items) {
				a.componentFamilyRows(c, family, searching)
			}
		})
		if a.libraryError != "" && g.library != nil && strings.HasPrefix(a.libraryError, g.title+": ") {
			components.Text(c, a.libraryError).Wrap().FontSize(12).TextColor(c.Theme().Danger).Padding(0, 8)
		}
	}
	if searching {
		assetCaption(c, fmt.Sprintf("%d of %d components match", matched, total)).Padding(12, 8, 0)
		return
	}
	a.vendoredLibraryUses(c)
}

// componentFamilyRows is a component's row and, while unfolded, its variants'.
func (a *editorApp) componentFamilyRows(c *ui.Context, family componentFamily, searching bool) {
	if len(family.variants) == 0 {
		a.componentRow(c, family.componentItem, family.name, assetIndent, true, nil)
		return
	}
	key := "variants:" + family.id
	open := searching || a.assetsTab.open(key, true)
	a.componentRow(c, family.componentItem, family.name, assetIndent, true, func(hovered bool) {
		p := appPalette(c)
		label := "Show variants of " + family.name
		if open {
			label = "Hide variants of " + family.name
		}
		toggle := ui.ButtonBase(c).Label(label).Expanded(open).Height(28).Padding(0, 8, 0, 4).Radius(6).Gap(4).AlignItems(ui.Center)
		toggle.Children(func() {
			if !open {
				assetCaption(c, variantCount(len(family.variants)))
			}
			chevron := lucide.ChevronRight()
			if open {
				chevron = lucide.ChevronDown()
			}
			components.Icon(c, chevron).Size(14, 14).TextColor(p.tertiary)
		})
		// At rest an unfolded row looks like any other.
		if open && !hovered && !toggle.Focused() {
			toggle.Opacity(0)
		}
		if toggle.Clicked() && !searching {
			a.assetsTab.flip(key)
		}
	})
	if !open {
		return
	}
	for _, variant := range family.variants {
		a.componentRow(c, variant, family.name+" / "+variant.name, variantIndent, false, nil)
	}
}

func variantCount(n int) string {
	if n == 1 {
		return "1 variant"
	}
	return strconv.Itoa(n) + " variants"
}

// componentRow places the component on a click, or where it is dragged to.
// label is its full name; a variant shows only item.name.
func (a *editorApp) componentRow(c *ui.Context, item componentItem, label string, indent float32, icon bool, trailing func(hovered bool)) {
	p := appPalette(c)
	row := ui.Row(c.Key("component-" + item.id)).FillWidth().Radius(6).AlignItems(ui.Center)
	hovered := row.Hovered()
	if hovered {
		row.Background(p.raised)
	}
	row.Children(func() {
		place := ui.ButtonBase(c).Label(label).Width(0).Grow(1).Height(28).Padding(0, 8, 0, indent).Radius(6).Gap(8).AlignItems(ui.Center)
		place.Children(func() {
			ink := p.muted
			if icon {
				ink = p.text
				components.Icon(c, lucide.Component()).Size(14, 14).TextColor(p.tertiary)
			}
			components.Text(c, item.name).FontSize(13).TextColor(ink).Grow(1).MinWidth(0).SingleLine()
			if hovered {
				components.Icon(c, lucide.Plus()).Size(14, 14).TextColor(p.muted)
			}
		})
		place.Drag("component:" + item.id)
		if place.Clicked() {
			a.placeComponent(item.id)
		}
		if trailing != nil {
			trailing(hovered)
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

func (a *editorApp) stopUsingLibraryButton(c *ui.Context, name, alias string) {
	components.IconButton(c, lucide.Unplug(), "Stop using "+name, components.IconButtonCompact).
		Tooltip("Remove " + name + " from this design").TextColor(appPalette(c).tertiary).OnClick(func() {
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
func (a *editorApp) vendoredLibraryUses(c *ui.Context) {
	project := a.activeProject()
	if project == nil {
		return
	}
	a.projectLibs.refresh(*project, false)
	for _, lib := range a.projectLibs.items {
		if lib.Err != nil || a.cv.Doc.ImportsPath(lib.Path) {
			continue
		}
		components.Button(c.Key("use-library-"+lib.Slug), "Use "+lib.Name, components.ButtonGhost).Height(28).Padding(0, 8).Radius(6).
			TextColor(appPalette(c).muted).Tooltip("Add " + lib.Name + " components to this design").OnClick(func() {
			if _, err := a.cv.WS.UseLibrary(lib.Path); err != nil {
				a.systemError = err.Error()
			}
		})
	}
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
func (a *editorApp) assetTokens(c *ui.Context, owner *ble.Document, alias string, total int) {
	if owner != nil {
		a.systemApplyAssets(c, alias, owner)
		if !a.tokenSearching() {
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(appPalette(c).border)
		}
	}
	a.variables(c)
	if a.tokenSearching() {
		matched := 0
		if owner != nil {
			matched = a.matchingTokens(catalogueTokensOf(owner)).count()
		}
		if a.cv.Doc.DesignSystem() == nil {
			matched += len(a.matchingNames(slices.Collect(maps.Keys(a.cv.Doc.Variables))))
		}
		assetCaption(c, fmt.Sprintf("%d of %d tokens match", matched, total)).Padding(12, 8, 0)
	}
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
func (a *editorApp) systemApplyAssets(c *ui.Context, alias string, library *ble.Document) {
	s := a.cv
	p := appPalette(c)
	prefix := ""
	if alias != "" {
		prefix = alias + ":"
	}
	searching := a.tokenSearching()
	shown := a.matchingTokens(catalogueTokensOf(library))
	paint, text := false, false
	for _, e := range s.SelectionNodes() {
		paint = paint || supportsPaint(e)
		text = text || e.Node.Type == "text"
	}
	theme := s.Doc.DefaultTheme()
	value := func(name string) string {
		v, err := s.Doc.Eval("$"+prefix+name, theme)
		if err != nil {
			return err.Error()
		}
		return tokenString(v)
	}
	colourRow := func(name, label string) {
		reference := "$" + prefix + name
		shown := value(name)
		apply := func(property string) {
			if !paint {
				s.Status = "Select a layer to apply a colour."
				return
			}
			a.showError(s.applyToken(property, reference))
		}
		row := assetTokenRow(c, "system-token-"+reference, "Apply fill "+name, func() { tokenSwatch(c, shown, 14, 4) }, label, shown)
		row.ContextMenu(func(m *ui.Menu) {
			if m.Item("Apply as fill").Chosen() {
				apply("fill")
			}
			if m.Item("Apply as stroke").Chosen() {
				apply("stroke")
			}
		})
		if row.Clicked() {
			apply("fill")
		}
	}
	plainRow := func(name string, icon *ui.SVG) {
		row := ui.Row(c.Key("system-token-$"+prefix+name)).FillWidth().Height(28).Padding(0, 8, 0, assetIndent).Gap(8).AlignItems(ui.Center)
		tokenRowContent(c, row, func() { components.Icon(c, icon).Size(14, 14).TextColor(p.tertiary) }, name, value(name))
	}

	if len(shown.colours) > 0 {
		a.assetSection(c, "tokens:colours", lucide.Palette(), "Colours", len(shown.colours), true, searching, nil, func() {
			groups := map[string][]string{}
			for _, name := range shown.colours {
				group, _ := colourGroup(name)
				groups[group] = append(groups[group], name)
			}
			for _, group := range slices.Sorted(maps.Keys(groups)) {
				names := groups[group]
				rows := func() {
					for _, name := range names {
						_, label := colourGroup(name)
						colourRow(name, label)
					}
				}
				if group == "" {
					rows()
					continue
				}
				values := make([]string, len(names))
				for i, name := range names {
					values[i] = value(name)
				}
				a.colourSubgroup(c, group, values, searching, rows)
			}
		})
	}
	if len(shown.sizes) > 0 {
		a.assetSection(c, "tokens:sizes", lucide.Ruler(), "Spacing and radius", len(shown.sizes), false, searching, nil, func() {
			for _, name := range shown.sizes {
				icon := lucide.MoveHorizontal
				if strings.Contains(strings.ToLower(name), "radius") {
					icon = lucide.SquareRoundCorner
				}
				plainRow(name, icon())
			}
		})
	}
	if len(shown.styles) > 0 {
		a.assetSection(c, "tokens:styles", lucide.Type(), "Text styles", len(shown.styles), false, searching, nil, func() {
			for _, name := range shown.styles {
				summary := a.textStyleSummary(alias, library.DesignSystem().TextStyles[name])
				row := assetTokenRow(c, "apply-style-"+name, "Apply text style "+name, func() { components.Icon(c, lucide.Type()).Size(14, 14).TextColor(p.tertiary) }, name, summary)
				if row.Clicked() {
					if !text {
						s.Status = "Select a text layer to apply a text style."
						continue
					}
					a.showError(s.applyTextStyle(alias, name))
				}
			}
		})
	}
	if len(shown.others) > 0 {
		a.assetSection(c, "tokens:others", lucide.Hash(), "Other tokens", len(shown.others), false, searching, nil, func() {
			for _, name := range shown.others {
				if library.Variables[name].Type == "color" {
					colourRow(name, name)
					continue
				}
				plainRow(name, lucide.Hash())
			}
		})
	}
}

// colourSubgroup is a foldable run of colours, previewing them while folded or
// not.
func (a *editorApp) colourSubgroup(c *ui.Context, group string, values []string, forceOpen bool, rows func()) {
	p := appPalette(c)
	key := "tokens:colours:" + group
	open := forceOpen || a.assetsTab.open(key, false)
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	head := assetButton(c, key, group, 8).Expanded(open)
	head.Children(func() {
		components.Icon(c, chevron).Size(14, 14).TextColor(p.tertiary)
		components.Text(c, group).FontSize(13).MinWidth(0).SingleLine()
		ui.Spacer(c).Grow(1)
		ui.Row(c).Gap(2).Children(func() {
			// Enough for a palette; a longer run would push the name out.
			for _, value := range values[:min(len(values), 10)] {
				tokenSwatch(c, value, 10, 2)
			}
		})
		assetCaption(c, strconv.Itoa(len(values))).Width(16).TextAlign(ui.End)
	})
	if head.Clicked() && !forceOpen {
		a.assetsTab.flip(key)
	}
	if open {
		rows()
	}
}

func tokenSwatch(c *ui.Context, value string, size, radius float32) {
	swatch := ui.Box(c).Size(size, size).Shrink(0).Radius(radius).Border(1, appPalette(c).strong)
	if colour, ok := render.ParseColor(value); ok {
		swatch.Background(colour)
	}
}

// assetTokenRow is a token that does something when clicked.
func assetTokenRow(c *ui.Context, key, label string, leading func(), name, value string) ui.Element {
	row := assetButton(c, key, label, assetIndent)
	tokenRowContent(c, row, leading, name, value)
	return row
}

// tokenRowContent fills a token's row: its preview, name and value.
func tokenRowContent(c *ui.Context, row ui.Element, leading func(), name, value string) {
	row.Children(func() {
		leading()
		components.Text(c, name).FontSize(13).Grow(1).MinWidth(0).SingleLine()
		components.Text(c, value).Font(monoFont).FontSize(12).TextColor(appPalette(c).muted).MaxWidth(150).SingleLine()
	})
}

// variables is the section of values only this design uses, edited in place.
func (a *editorApp) variables(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	searching := a.tokenSearching()
	names := a.matchingNames(slices.Sorted(maps.Keys(s.Doc.Variables)))
	if searching && len(names) == 0 {
		return
	}
	// A design system's variables are the tokens listed above it.
	startsOpen := s.Doc.DesignSystem() == nil
	a.assetSection(c, "tokens:variables", lucide.Variable(), "This design's variables", len(names), startsOpen, searching, nil, func() {
		if len(s.Doc.Variables) == 0 {
			assetCaption(c, "Values only this design uses. None yet.").Wrap().Padding(0, 8, 4, assetIndent)
		}
		theme := ble.Theme{}
		for axis, values := range s.Doc.AvailableThemes() {
			if len(values) > 0 {
				theme[axis] = s.Doc.DefaultTheme()[axis]
				if theme[axis] == "" {
					theme[axis] = values[0]
				}
			}
		}
		for _, name := range names {
			ui.Column(c.Key("asset-variable-"+name)).FillWidth().Gap(6).Padding(8).Border(1, p.border).Radius(6).Children(func() {
				a.tokenNameField(c, name)
				a.tokenValueField(c, name, theme, true)
				ui.Row(c).Gap(6).Children(func() {
					components.Button(c, "Duplicate", components.ButtonGhost).Label("Duplicate token " + name).OnClick(func() {
						_ = s.WS.EditSimple("Duplicate variable", func(d *ble.Document) { d.DuplicateVariable(name) })
					})
					components.Button(c, "Delete", components.ButtonGhost).Label("Delete token " + name).OnClick(func() {
						_ = s.WS.EditSimple("Delete variable", func(d *ble.Document) { d.DeleteVariable(name) })
					})
				})
			})
		}
		if searching {
			return
		}
		add := assetButton(c, "add-variable", "Add variable", assetIndent)
		add.Children(func() {
			components.Icon(c, lucide.Plus()).Size(14, 14).TextColor(p.muted)
			components.Text(c, "Add variable").FontSize(13).TextColor(p.muted)
		})
		components.MenuButton(c, add, func(m *components.Menu) {
			for _, kind := range ble.VariableTypes {
				if m.Item(strings.ToUpper(kind[:1]) + kind[1:]).Chosen() {
					_ = s.WS.EditSimple("Add variable", func(d *ble.Document) {
						d.AddVariable(kind, map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}[kind])
					})
				}
			}
		})
	})
}
