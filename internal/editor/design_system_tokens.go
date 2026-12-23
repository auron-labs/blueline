package editor

// design_system_tokens.go is the catalogue's token sections: the colour table,
// the spacing and shape tiles and tables, and the row where a token is named.
// The folding groups it lists them in serve the other sections too.

import (
	"blueline/internal/ble"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// tokenNaming is the name being typed in the catalogue: of a token being
// renamed or added, or of a text style to add.
type tokenNaming struct {
	source   string // the token renamed, or copied from; "" copies none
	kind     string
	renaming bool
	name     string
	err      string
}

var newTokenValues = map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}

// catalogueGroup is what one group of a section lists. The name "" stands for
// the token being added.
type catalogueGroup struct {
	name  string
	names []string
}

// sortByGroup orders names by their group, the ungrouped last, keeping their
// order within each.
func sortByGroup(names []string, group func(string) string) {
	slices.SortStableFunc(names, func(x, y string) int {
		switch gx, gy := group(x), group(y); {
		case gx == gy:
			return 0
		case gx == "":
			return 1
		case gy == "":
			return -1
		default:
			return strings.Compare(gx, gy)
		}
	})
}

// groupRuns splits names, ordered by group, into their groups.
func groupRuns(names []string, group func(string) string) []catalogueGroup {
	var groups []catalogueGroup
	for _, name := range names {
		if g := group(name); len(groups) == 0 || groups[len(groups)-1].name != g {
			groups = append(groups, catalogueGroup{name: g})
		}
		last := &groups[len(groups)-1]
		last.names = append(last.names, name)
	}
	return groups
}

// tokenNames are the colour tokens, or the others, that the search finds, in
// order of their group with the ungrouped last.
func (a *editorApp) tokenNames(colors bool) []string {
	d := a.cv.Doc
	system := d.DesignSystem()
	var names []string
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		variable := d.Variables[name]
		if variable == nil || (variable.Type == "color") != colors {
			continue
		}
		metadata := system.Tokens[name]
		if metadata.RenamedTo == "" && a.matches(name, metadata.Group, metadata.Description) {
			names = append(names, name)
		}
	}
	sortByGroup(names, a.tokenGroupName)
	return names
}

func (a *editorApp) tokenGroupName(name string) string {
	return a.cv.Doc.DesignSystem().Tokens[name].Group
}

// tokenGroups splits names into their groups, with the token being added under
// the one it copies.
func (a *editorApp) tokenGroups(names []string, adding *tokenNaming) []catalogueGroup {
	groups := groupRuns(names, a.tokenGroupName)
	if adding == nil {
		return groups
	}
	for i, group := range groups {
		if at := slices.Index(group.names, adding.source); at >= 0 {
			groups[i].names = slices.Insert(group.names, at+1, "")
		}
	}
	return groups
}

// addingToken is the token being added to the colours, or the other tokens.
func (a *editorApp) addingToken(colors bool) *tokenNaming {
	if n := a.catalogue.naming; n != nil && !n.renaming && (n.kind == "color") == colors {
		return n
	}
	return nil
}

func (a *editorApp) catalogueTokens(colors bool) {
	title, description := sectionSpacing, "Numbers shared by every design. Tiles show radius; bars show spacing at 4× scale."
	if colors {
		title, description = sectionColours, "Each mode side by side. Linked values show the colour they resolve to."
	}
	a.catalogueHeading(title, description, func() {
		ui.Row().Style(s.Gap(12), s.Align(s.End), s.Wrap(true)).Children(func() {
			a.tableControls()
			if colors {
				components.Button("New colour", components.ButtonPrimary).Style(s.Height(28)).OnClick(func() { a.startNewToken("color") })
			} else {
				a.newTokenMenu()
			}
		})
	})
	names := a.tokenNames(colors)
	adding := a.addingToken(colors)
	if len(names) == 0 && adding == nil {
		empty := "No tokens yet."
		if colors {
			empty = "No colours yet."
		}
		components.Text(empty).Style(s.TextColor(appPalette().muted))
		return
	}
	// A token that copies none is added above the groups.
	onTop := adding != nil && !slices.Contains(names, adding.source)
	groups := a.tokenGroups(names, adding)
	if colors {
		a.colorTable(groups, onTop)
		return
	}
	a.spacingGroups(groups, onTop)
}

func (a *editorApp) newTokenMenu() {
	button := components.Button("", components.ButtonSecondary).Label("New token").Style(s.Height(28))
	button.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			components.Text("New token")
			components.Icon(lucide.ChevronDown()).Style(s.Width(14), s.Height(14))
		})
	})
	button.PopoverMenuButton(func(m *ui.Menu) {
		for _, kind := range ble.VariableTypes {
			if kind != "color" {
				m.Item(tokenKindNames[kind]).OnClick(act(func() { a.startNewToken(kind) }))
			}
		}
	})
}

// startNewToken opens a row to name a new token, which copies the selected
// token of the same kind.
func (a *editorApp) startNewToken(kind string) {
	source := ""
	if sel := a.selection(); sel.kind == kindToken && a.cv.Doc.Variables[sel.name].Type == kind {
		source = sel.name
	}
	a.catalogue.naming = &tokenNaming{source: source, kind: kind, name: source[:strings.LastIndex(source, ".")+1]}
	delete(a.catalogue.collapsed, a.groupKey(a.cv.Doc.DesignSystem().Tokens[source].Group))
}

func (a *editorApp) startTokenRename(name string) {
	a.selectItem(kindToken, name)
	a.catalogue.naming = &tokenNaming{source: name, kind: a.cv.Doc.Variables[name].Type, renaming: true, name: name}
}

func validTokenName(name string) error {
	if !ble.ValidTokenName(name) {
		return errors.New("use a nonempty local token name without $ or : characters")
	}
	return nil
}

// submitTokenName renames or adds the token as named, keeping the field open
// with the reason when it cannot.
func (a *editorApp) submitTokenName() {
	n := a.catalogue.naming
	if n == nil {
		return
	}
	name := strings.TrimSpace(n.name)
	var err error
	switch {
	case n.renaming && name == n.source:
	case n.renaming:
		if err = validTokenName(name); err == nil {
			err = a.requestTokenRename(n.source, name)
		}
	default:
		err = a.addToken(n, name)
	}
	if err != nil {
		n.err = err.Error()
		return
	}
	a.catalogue.naming = nil
}

// addToken adds the token being named with the values and group of the one it
// copies, and selects it.
func (a *editorApp) addToken(n *tokenNaming, name string) error {
	if err := validTokenName(name); err != nil {
		return err
	}
	if strings.HasSuffix(name, ".") {
		return errors.New("finish the name after the last dot")
	}
	if a.cv.Doc.Variables[name] != nil {
		return fmt.Errorf("%s already exists", name)
	}
	err := a.catalogueEdit("Add token", "", func(d *ble.Document) error {
		variable := &ble.Variable{Type: n.kind, Value: newTokenValues[n.kind]}
		var metadata ble.TokenMetadata
		if source := d.Variables[n.source]; source != nil {
			variable.Value = ble.CloneValue(source.Value)
			from := d.DesignSystem().Tokens[n.source]
			metadata = ble.TokenMetadata{Group: from.Group, Unit: from.Unit, DTCGType: from.DTCGType}
		}
		if d.Variables == nil {
			d.Variables = map[string]*ble.Variable{}
		}
		d.Variables[name] = variable
		system := d.DesignSystem()
		if system.Tokens == nil {
			system.Tokens = map[string]ble.TokenMetadata{}
		}
		system.Tokens[name] = metadata
		return nil
	})
	if err == nil {
		a.selectItem(kindToken, name)
	}
	return err
}

// tokenNameEntry is the field a token is named in.
func (a *editorApp) tokenNameEntry(n *tokenNaming) {
	label := "New token name"
	if n.renaming {
		label = "New name for " + n.source
	}
	a.namingField(n, label, a.submitTokenName).Style(s.Font(monoFont), s.FontSize(12))
}

// namingField is the field for a name being typed, with why it was refused.
func (a *editorApp) namingField(n *tokenNaming, label string, submit func()) ui.Element {
	text := bound(func() string { return n.name }, func(v string) { n.name = v })
	field := nameField(label, text, submit, func() { a.catalogue.naming = nil })
	// The refusal stays by the field: later columns can be scrolled out of view.
	ui.Show(live(func() bool { return n.err != "" }), func() {
		ui.Text(live(func() string { return n.err })).Style(s.FontSize(11), s.TextColor(appPalette().danger))
	})
	return field
}

// namingHint says what Enter does with the name being typed.
func namingHint(n *tokenNaming) {
	hint := "Enter to add"
	if n.renaming {
		hint = "Enter to rename"
	}
	components.Text(hint).Style(s.Width(s.Fill), s.TextAlign(s.End), s.FontSize(12), s.TextColor(appPalette().muted))
}

// namingOf is what is being typed for the listed token, "" being the one added.
func (a *editorApp) namingOf(name string) *tokenNaming {
	if n := a.catalogue.naming; n != nil && (name == "" && !n.renaming || n.renaming && n.source == name) {
		return n
	}
	return nil
}

func (a *editorApp) groupKey(group string) string { return a.catalogue.section + "/" + group }

// groupToggle is a group's heading, which folds it, and reports whether it is
// open.
func (a *editorApp) groupToggle(group string, count int) bool {
	p := appPalette()
	key := a.groupKey(group)
	label := group
	if label == "" {
		label = noGroup
	}
	open := bound(func() bool { return !a.catalogue.collapsed[key] }, func(v bool) {
		if a.catalogue.collapsed == nil {
			a.catalogue.collapsed = map[string]bool{}
		}
		if v {
			delete(a.catalogue.collapsed, key)
		} else {
			a.catalogue.collapsed[key] = true
		}
	})
	chevron := lucide.ChevronRight
	if open.Peek() {
		chevron = lucide.ChevronDown
	}
	ui.CollapsibleBase(open).Trigger.Label("Toggle group "+label).Style(s.Height(32), s.Padding(0, 4), s.Gap(8), s.Align(s.Center), s.AlignSelf(s.Start), s.Radius(6)).Children(func() {
		navIcon(chevron(), 14)
		components.Text(label).Style(s.FontSize(13), s.FontWeight(500))
		components.Text(strconv.Itoa(count)).Style(s.FontSize(12), s.TextColor(p.tertiary))
	})
	return open.Peek()
}

// count is how many items the group holds, without the one being added.
func (g catalogueGroup) count() int {
	if slices.Contains(g.names, "") {
		return len(g.names) - 1
	}
	return len(g.names)
}

// tokenTable is a table as wide as the view, which scrolls sideways where its
// columns do not fit.
func tokenTable(key string, columns []ui.TableColumn, rows func()) {
	var least float32
	for _, column := range columns {
		least += max(column.Width, column.MinWidth)
	}
	view := ui.ScrollView().Key(key).Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.NoShrink(true))
	size := view.Size()
	view.Children(func() {
		// A sideways scroll would size the table by its longest text, so the
		// width is set from the view's.
		width := func() float32 { return max(size.Get().Width, least) }
		ui.Column().Style(s.Width(width), s.NoShrink(true)).Children(func() {
			components.Table(nil, columns, rows).Style(s.FontSize(12))
		})
	})
}

// tokenRow is a token's row, or with name "" the row of the one being added.
// Clicking selects the token and double-clicking renames it.
func (a *editorApp) tokenRow(name string, cell func(col int)) {
	p := appPalette()
	key, label, selected := name, "$"+name, a.selected(kindToken, name)
	if name == "" {
		key, label, selected = "new-token", "New token", func() bool { return true }
	}
	row := components.TableRow(key, label, selected, cell)
	row.Style(s.MinHeight(36), s.Radius(6), s.Background(s.Transparent), s.Checked(s.Background(p.subtle)))
	if name == "" {
		return
	}
	row.OnClick(func() { a.selectItem(kindToken, name) })
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
			a.startTokenRename(name)
		}
	})
}

// tokenNameCell shows the token's name, or the field it is being named in.
func (a *editorApp) tokenNameCell(name string) {
	if n := a.namingOf(name); n != nil {
		a.tokenNameEntry(n)
		return
	}
	components.Text(name).Style(s.Font(monoFont), s.FontSize(12), s.MinWidth(0), s.SingleLine(true))
}

// tokenNoteCell shows the token's usage notes, or while it is being named what
// Enter does.
func (a *editorApp) tokenNoteCell(name string) {
	if n := a.namingOf(name); n != nil {
		namingHint(n)
		return
	}
	ui.Text(live(func() string {
		if note := a.cv.Doc.DesignSystem().Tokens[name].Description; note != "" {
			return note
		}
		return "—"
	})).Style(s.FontSize(12), s.TextColor(appPalette().muted), s.MinWidth(0), s.SingleLine(true))
}

// matrixThemes are the modes of the axis the token sections list values by,
// each with the previewed mode of every other axis. A system without modes has
// one unnamed theme.
func (a *editorApp) matrixThemes() (modes []string, themes []ble.Theme) {
	axis := a.catalogueMatrixAxis()
	modes = a.cv.Doc.Themes[axis]
	for _, mode := range modes {
		theme := a.catalogueTheme()
		theme[axis] = mode
		themes = append(themes, theme)
	}
	if len(themes) == 0 {
		themes = []ble.Theme{a.catalogueTheme()}
	}
	return modes, themes
}

// shownToken is the token whose values a row shows: the one being added shows
// those it copies.
func (a *editorApp) shownToken(name string) string {
	if n := a.namingOf(name); name == "" && n != nil {
		return n.source
	}
	return name
}

// tokenValueCell shows the value the listed token has in theme's modes: a
// colour's swatch, and for a link the token and what it resolves to.
func (a *editorApp) tokenValueCell(name string, theme ble.Theme) {
	p := appPalette()
	source := a.shownToken(name)
	kind := ""
	if variable := a.cv.Doc.Variables[source]; variable != nil {
		kind = variable.Type
	} else if n := a.namingOf(name); n != nil {
		kind = n.kind
	}
	value := func() any {
		if a.cv.Doc.Variables[source] == nil {
			return newTokenValues[kind]
		}
		value, _ := a.cv.Doc.VariableValue(source, theme)
		return value
	}
	resolve := func() (any, error) {
		if a.cv.Doc.Variables[source] == nil {
			return value(), nil
		}
		return a.cv.Doc.Eval("$"+source, theme)
	}
	resolved := func() string { resolved, _ := resolve(); return tokenString(resolved) }
	linked := func() string {
		linked, _ := ble.VarName(value())
		if kind == "color" {
			// The table is of colours, so their common prefix says nothing.
			return strings.TrimPrefix(linked, "color.")
		}
		return linked
	}
	swatch := func() (s.Color, bool) {
		if kind != "color" {
			return s.Color{}, false
		}
		c, err := s.ParseHex(resolved())
		return c, err == nil
	}
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Show(live(func() bool { _, ok := swatch(); return ok }), func() {
			ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Radius(3), s.BorderWidth(1), s.BorderColor(p.strong), s.Background(live(func() s.Color { col, _ := swatch(); return col })))
		})
		ui.Show(live(func() bool { return linked() != "" }), func() {
			tokenIcon()
			ui.Text(live(linked)).Style(s.Font(monoFont), s.FontSize(12), s.MinWidth(0), s.SingleLine(true))
			ui.Text(live(resolved)).Style(s.Font(monoFont), s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true), s.NoShrink(true))
		}, func() {
			text := ui.Text(live(resolved)).Style(s.MinWidth(0), s.SingleLine(true))
			if kind == "color" {
				text.Style(s.Font(monoFont))
			}
		})
	})
	failed := func() bool { _, err := resolve(); return err != nil }
	ui.Show(live(failed), func() {
		ui.Text(live(func() string { _, err := resolve(); return fmt.Sprint(err) })).Style(s.FontSize(11), s.TextColor(p.danger))
	})
}

func (a *editorApp) colorTable(groups []catalogueGroup, onTop bool) {
	modes, themes := a.matrixThemes()
	columns := []ui.TableColumn{{Title: "Token", MinWidth: 220, Fixed: true}}
	for i, mode := range modes {
		if i == 0 {
			mode += " · default"
		}
		columns = append(columns, ui.TableColumn{ID: "mode-" + modes[i], Title: mode, MinWidth: 170, Fixed: true})
	}
	if len(modes) == 0 {
		columns = append(columns, ui.TableColumn{Title: "Value", MinWidth: 170, Fixed: true})
	}
	columns = append(columns, ui.TableColumn{Title: "Usage notes", MinWidth: 180, Fixed: true})
	row := func(name string) {
		a.tokenRow(name, func(col int) {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
				switch {
				case col == 0:
					a.tokenNameCell(name)
				case col <= len(themes):
					a.tokenValueCell(name, themes[col-1])
				default:
					a.tokenNoteCell(name)
				}
			})
		})
	}
	tokenTable("colour-table", columns, func() {
		if onTop {
			row("")
		}
		for _, group := range groups {
			if !a.groupToggle(group.name, group.count()) {
				continue
			}
			for _, name := range group.names {
				row(name)
			}
		}
	})
}

// isRadiusToken is whether the number token rounds corners, which shows as a
// tile rather than a length.
func isRadiusToken(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "radius") || strings.Contains(name, "corner")
}

// isTile is whether the listed token shows as a radius tile.
func (a *editorApp) isTile(name string) bool {
	source := a.shownToken(name)
	variable := a.cv.Doc.Variables[source]
	return variable != nil && variable.Type == "number" && isRadiusToken(source)
}

// resolvesPerMode is whether what the token resolves to differs between the
// modes the tables list: an alias of a token that varies does, though its own
// value is the same in each (see ownValueVaries).
func (a *editorApp) resolvesPerMode(name string) bool {
	_, themes := a.matrixThemes()
	first, _ := a.cv.Doc.Eval("$"+name, themes[0])
	return slices.ContainsFunc(themes[1:], func(theme ble.Theme) bool {
		value, _ := a.cv.Doc.Eval("$"+name, theme)
		return tokenString(value) != tokenString(first)
	})
}

// wideValues is whether the value column has to hold more than a plain number.
func (a *editorApp) wideValues() bool {
	return slices.ContainsFunc(a.tokenNames(false), func(name string) bool {
		variable := a.cv.Doc.Variables[name]
		_, linked := ble.VarName(variable.Value)
		return variable.Type != "number" || linked || a.resolvesPerMode(name)
	})
}

// tokenModeValues shows the token's one value, or where the modes differ each
// mode's under its name.
func (a *editorApp) tokenModeValues(name string) {
	source := a.shownToken(name)
	differs := func() bool { return a.cv.Doc.Variables[source] != nil && a.resolvesPerMode(source) }
	ui.DynamicOn(live(differs), func(differs bool) {
		modes, themes := a.matrixThemes()
		if !differs {
			a.tokenValueCell(name, themes[0])
			return
		}
		for i, mode := range modes {
			ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Text(mode).Style(s.FontSize(11), s.TextColor(appPalette().tertiary), s.SingleLine(true), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.tokenValueCell(name, themes[i]) })
			})
		}
	})
}

// spacingGroups lists each group's radius tokens as tiles and the rest in a
// table.
func (a *editorApp) spacingGroups(groups []catalogueGroup, onTop bool) {
	valueWidth := float32(64)
	if a.wideValues() {
		valueWidth = 220
	}
	columns := []ui.TableColumn{
		{Title: "Token", MinWidth: 200, Fixed: true},
		{Title: "Value", Width: valueWidth, Fixed: true},
		{Title: "Scale", MinWidth: 140, Fixed: true},
		{Title: "Usage notes", MinWidth: 180, Fixed: true},
	}
	list := func(key string, names []string) {
		tiles := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !a.isTile(name) })
		rows := slices.DeleteFunc(slices.Clone(names), a.isTile)
		if len(tiles) > 0 {
			ui.Box().Key("tiles-"+key).Style(s.Width(s.Fill), s.Gap(12), s.Columns(s.RepeatAutoFill(s.Fr(1).Min(150)))).Children(func() {
				for _, name := range tiles {
					a.radiusTile(name)
				}
			})
		}
		if len(rows) > 0 {
			tokenTable("table-"+key, columns, func() {
				for _, name := range rows {
					a.spacingRow(name)
				}
			})
		}
	}
	if onTop {
		list("new", []string{""})
	}
	for _, group := range groups {
		ui.Column().Key("token-group-"+group.name).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
			if a.groupToggle(group.name, group.count()) {
				list(group.name, group.names)
			}
		})
	}
}

func (a *editorApp) spacingRow(name string) {
	a.tokenRow(name, func(col int) {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
			switch col {
			case 0:
				a.tokenNameCell(name)
			case 1:
				a.tokenModeValues(name)
			case 2:
				a.scaleBar(a.shownToken(name))
			default:
				a.tokenNoteCell(name)
			}
		})
	})
}

// scaleBar draws a number token at four times its length. A text style's
// numbers are not lengths to compare.
func (a *editorApp) scaleBar(name string) {
	variable := a.cv.Doc.Variables[name]
	if variable == nil || variable.Type != "number" || strings.HasPrefix(name, "type.") {
		return
	}
	width := live(func() float32 {
		value, _ := a.cv.Doc.Eval("$"+name, a.catalogueTheme())
		number, _ := ble.Number(value)
		return float32(max(0, min(number*4, 300)))
	})
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Box().Style(s.Width(width), s.Height(8), s.MinWidth(0), s.Shrink(1), s.Radius(2), s.Background(appPalette().accent))
	})
}

// radiusTile is a radius token drawn on a square's corners, or with name "" the
// tile of the one being added.
func (a *editorApp) radiusTile(name string) {
	p := appPalette()
	source := a.shownToken(name)
	naming := a.namingOf(name)
	look := s.Of(s.Width(s.Fill), s.MinWidth(0), s.Padding(8, 12, 12, 12), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border), s.TextAlign(s.Start))
	radius := live(func() float32 {
		value, _ := a.cv.Doc.Eval("$"+source, a.catalogueTheme())
		number, _ := ble.Number(value)
		return float32(max(0, min(number, 28)))
	})
	body := func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(88), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Box().Style(s.Width(56), s.Height(56), s.Radius(radius), s.BorderWidth(1), s.BorderColor(p.strong), s.Background(p.raised))
			})
			differs := func() bool { return name != "" && a.resolvesPerMode(name) }
			ui.DynamicOn(live(differs), func(differs bool) {
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.tokenNameCell(name) })
						if !differs {
							ui.Column().Style(s.NoShrink(true)).Children(func() { a.tokenModeValues(name) })
						}
					})
					if differs {
						a.tokenModeValues(name)
					}
				})
			})
			a.tokenNoteCell(name)
		})
	}
	if naming != nil {
		ui.Column().Key("tile-"+name).Style(look, s.Background(p.subtle), s.BorderColor(p.accent)).Children(body)
		return
	}
	tile := components.Button("", components.ButtonGhost).Key(name).Label("$"+name).Selected(a.selected(kindToken, name)).
		Style(look, s.Height(s.Auto), s.Checked(s.Background(p.subtle), s.TextColor(p.text), s.BorderColor(p.accent)))
	tile.OnClick(func() { a.selectItem(kindToken, name) })
	tile.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
			a.startTokenRename(name)
		}
	})
	tile.Children(body)
}
