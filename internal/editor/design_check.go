package editor

// design_check.go is the inspector's Design tab: the errors and warnings of the
// design, or of the selected layers, with the fixes that rewrite them.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// layersListed is how many layers an open token row lists.
const layersListed = 6

// noSelection is designIssues.wholeFor once the person chose the selection's
// issues while nothing was selected.
const noSelection = "\x00"

// designIssues is what the Design tab keeps between views.
type designIssues struct {
	// wholeFor is the selection for which the whole design stays listed. Any
	// other selection narrows the tab to it.
	wholeFor string
	toggled  map[string]bool // groups folded or unfolded from how they start
	listed   map[string]bool // token rows that list their layers
	folds    int             // counts the changes of toggled and listed
	bound    []literalGroup  // token rows bound from the tab
	// repeats are the layers that could be one component, as of repeatsOf.
	repeats   []ble.ComponentCandidate
	repeatsOf designStateKey
	// layers are the drawn layers by id, as of the layout layersOf.
	layers   map[string]*ble.Expanded
	layersOf *ble.LaidOut
}

// issueView is what the Design tab shows: the findings of the whole design or,
// narrowed, of the selected layers.
type issueView struct {
	narrowed bool
	selected []*ble.Expanded
	findings []ble.BindingFinding
	repeats  []ble.ComponentCandidate
}

func (s *canvas) selectNode(nodeID string) {
	for path, e := range s.layout().Paths() {
		if e.Node.ID == nodeID && s.DocNode(e) != nil {
			s.Sel = []string{path}
			return
		}
	}
}

// connectable counts the literal findings that have a token to bind to.
func connectable(findings []ble.BindingFinding) int {
	n := 0
	for _, f := range findings {
		if f.Kind == ble.FindingLiteral && len(f.SuggestedTokens) > 0 {
			n++
		}
	}
	return n
}

// findingIsError says whether a finding is a break the design cannot be used
// with, as opposed to something to tidy.
func findingIsError(f ble.BindingFinding) bool {
	switch f.Kind {
	case ble.FindingMissingToken, ble.FindingUnresolvedToken, ble.FindingDetachedInstance, ble.FindingUnknownIcon, ble.FindingScriptError:
		return true
	}
	return false
}

// findingCounts is how many findings are errors and how many are warnings;
// suggestions are neither.
func findingCounts(findings []ble.BindingFinding) (errors, warnings int) {
	for _, f := range findings {
		if f.Advisory {
			continue
		}
		if findingIsError(f) {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

// issuesKey is what the Design tab is built from. The view is made again only
// when it changes, so that a menu stays open meanwhile.
type issuesKey struct {
	design              designStateKey
	selection, wholeFor string
	findings, folds     int
	dragging            bool
}

func (a *editorApp) issuesKey() issuesKey {
	return issuesKey{a.designStateKey(), a.selectionKey(), a.issues.wholeFor, len(a.cv.CheckFindings()), a.issues.folds, a.cv.drag != nil}
}

// designPanel lists what is wrong with the design or the selection.
func (a *editorApp) designPanel() {
	ui.DynamicOn(live(a.issuesKey), func(issuesKey) {
		view := a.issueView()
		ui.Column().Style(style.Width(style.Fill), style.Padding(16, 16, 12), style.Gap(16)).Children(func() {
			a.issueScope(view)
			if view.narrowed {
				a.selectionHeading(view)
			} else {
				a.designSummary(view)
			}
		})
		if view.narrowed && len(view.selected) == 0 {
			return
		}
		a.issueGroups(view)
	})
}

func (a *editorApp) selectionKey() string { return strings.Join(a.cv.Sel, "\x00") }

func (a *editorApp) issueView() issueView {
	s := a.cv
	key := a.selectionKey()
	view := issueView{selected: s.SelectionNodes(), findings: s.CheckFindings(), repeats: a.repeatedLayers()}
	view.narrowed = key != a.issues.wholeFor
	if key == "" {
		view.narrowed = a.issues.wholeFor == noSelection
	}
	if !view.narrowed {
		return view
	}
	ids := map[string]bool{}
	for _, e := range view.selected {
		ids[e.Path()] = true
		// A layer inside an instance shares its id with the component's.
		if s.DocNode(e) != nil {
			ids[e.Node.ID] = true
		}
	}
	chosen := func(id string) bool { return ids[id] }
	view.findings = slices.DeleteFunc(view.findings, func(f ble.BindingFinding) bool {
		return !chosen(f.NodeID) && !chosen(f.With) && !slices.ContainsFunc(f.Spilling, chosen)
	})
	view.repeats = slices.DeleteFunc(slices.Clone(view.repeats), func(c ble.ComponentCandidate) bool {
		return !slices.ContainsFunc(c.Occurrences, func(o ble.ComponentOccurrence) bool { return chosen(o.NodeID) })
	})
	return view
}

// repeatedLayers is found again when the design changes, but not for each step
// of a drag.
func (a *editorApp) repeatedLayers() []ble.ComponentCandidate {
	if key := a.designStateKey(); key != a.issues.repeatsOf && a.cv.drag == nil {
		a.issues.repeats, a.issues.repeatsOf = a.cv.Doc.RepeatedLayers(), key
	}
	return a.issues.repeats
}

// issueScope switches between the whole design and the selection.
func (a *editorApp) issueScope(view issueView) {
	current, selection := "whole", "Selection"
	if view.narrowed {
		current = "selection"
	}
	if n := len(view.selected); n > 0 {
		selection += " · " + strconv.Itoa(n)
	}
	segmented("issue-scope", current, []segment{
		{value: "whole", label: "Whole design", text: "Whole design"},
		{value: "selection", label: selection, text: selection},
	}, func(scope string) {
		switch {
		case scope == "whole":
			a.issues.wholeFor = a.selectionKey()
		case len(a.cv.Sel) == 0:
			a.issues.wholeFor = noSelection
		default:
			a.issues.wholeFor = ""
		}
	})
}

// systemName is the design system the design's tokens come from.
func (a *editorApp) systemName() string {
	if _, title := a.linkedSystem(); title != "" {
		return title
	}
	if system := a.cv.Doc.DesignSystem(); system != nil {
		return system.Title
	}
	return ""
}

// designSummary counts the problems of the design, offers to bind what has a
// token and says so when there is nothing to fix.
func (a *editorApp) designSummary(view issueView) {
	s := a.cv
	p := appPalette()
	errs, warns := findingCounts(view.findings)
	system := a.systemName()
	if errs+warns == 0 {
		checked := "Checked " + countNoun(s.Doc.ScreenCount(), "screen")
		if system != "" {
			checked += " against " + system
		}
		nothingToFix(checked + " after your last change.")
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(20), style.Align(style.Center)).Children(func() {
		for _, count := range []struct {
			n      int
			noun   string
			icon   *ui.SVG
			colour style.Color
		}{{errs, "error", lucide.CircleAlert(), p.danger}, {warns, "warning", lucide.TriangleAlert(), p.warning}} {
			ui.Row().Key("count-"+count.noun).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon(count.icon).Style(style.Width(14), style.Height(14), style.TextColor(count.colour))
				components.Text(countNoun(count.n, count.noun)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
			})
		}
	})
	n := connectable(view.findings)
	if n == 0 {
		return
	}
	if system == "" {
		system = "the design system"
	}
	text := groupedCount(n) + " of them are values that already have a token in " + system + ". Binding them keeps these screens in step when the system changes."
	button := "Bind " + countNoun(n, "value") + " to tokens"
	if n == 1 {
		text = "1 of them is a value that already has a token in " + system + ". Binding it keeps these screens in step when the system changes."
		button = "Bind 1 value to its token"
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		components.Text(text).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
		components.Button(button, components.ButtonOutline).Key("check-bind-all").Style(style.Width(style.Fill), style.Height(28)).OnClick(func() {
			_, err := s.WS.ConnectTokens()
			a.showError(err)
		})
	})
}

func nothingToFix(detail string) {
	p := appPalette()
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Icon(lucide.CircleCheck()).Style(style.Width(16), style.Height(16), style.TextColor(p.success))
			components.Text("Nothing to fix").Style(style.FontSize(13), style.FontWeight(500))
		})
		components.Text(detail).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
	})
}

// selectionHeading names the layer the tab is narrowed to.
func (a *editorApp) selectionHeading(view issueView) {
	p := appPalette()
	muted := func(text string) {
		components.Text(text).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
	}
	switch len(view.selected) {
	case 0:
		muted("Select a layer to see its issues.")
		return
	case 1:
		trail := layerTrail(view.selected[0])
		ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			components.Text(trail[len(trail)-1]).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
			muted(strings.Join(trail, " › "))
		})
	default:
		components.Text(countNoun(len(view.selected), "layer")).Style(style.FontSize(13), style.FontWeight(500))
	}
	if errs, warns := findingCounts(view.findings); errs+warns == 0 {
		nothingToFix("Nothing selected needs changing.")
	}
}

// issueName is what the tab calls a layer: its name, or the words of a text
// layer that has none.
func issueName(n *ble.Node) string {
	if content := n.Str("content"); n.Type == "text" && n.Str("name") == "" && content != "" {
		return content
	}
	return n.Label()
}

// layerTrail is the names from the screen down to the layer.
func layerTrail(e *ble.Expanded) []string {
	var names []string
	for ; e != nil; e = e.Parent {
		names = append(names, issueName(e.Node))
	}
	slices.Reverse(names)
	return names
}

// issueLayer is the layer a finding names, as it is drawn; nil when it is not.
// The layers are indexed once a layout, as a group can have thousands of rows.
func (a *editorApp) issueLayer(id string) *ble.Expanded {
	laid := a.cv.layout()
	if a.issues.layersOf != laid {
		a.issues.layers, a.issues.layersOf = map[string]*ble.Expanded{}, laid
		var index func(e *ble.Expanded)
		index = func(e *ble.Expanded) {
			if n := a.cv.DocNode(e); n != nil && a.issues.layers[n.ID] == nil {
				a.issues.layers[n.ID] = e
			}
			for _, child := range e.Children {
				index(child)
			}
		}
		for _, root := range laid.Roots {
			index(root)
		}
	}
	if e := a.issues.layers[id]; e != nil {
		return e
	}
	return laid.Find(id)
}

// layerName is the layer's own name, and layerTitle names its screen too.
func (a *editorApp) layerName(id string) string {
	if e := a.issueLayer(id); e != nil {
		return issueName(e.Node)
	}
	if n := a.cv.Doc.FindLocal(id); n != nil {
		return issueName(n)
	}
	return id
}

func (a *editorApp) layerTitle(id string) string {
	e := a.issueLayer(id)
	if e == nil || e.Parent == nil {
		return a.layerName(id)
	}
	trail := layerTrail(e)
	return trail[0] + " › " + trail[len(trail)-1]
}

func (a *editorApp) layerGlyph(id string) *ui.SVG {
	if e := a.issueLayer(id); e != nil {
		return layerIcon(e.Node)
	}
	return lucide.Square()
}

// selectIssueLayers selects layers from the tab, which keeps listing what it
// listed.
func (a *editorApp) selectIssueLayers(narrowed bool, ids ...string) {
	a.showError(a.cv.SelectByID(ids))
	if !narrowed {
		a.issues.wholeFor = a.selectionKey()
	}
}

// issueGroups lists the groups of problems, then the suggestions.
func (a *editorApp) issueGroups(view issueView) {
	groups, advisory := groupFindings(view.findings)
	if !view.narrowed {
		groups = a.withBoundRows(groups)
	}
	errorsAbove := false
	for i, g := range groups {
		isError := len(g.findings) > 0 && findingIsError(g.findings[0])
		// A line ends the summary or heading, and another the errors.
		ruled := i == 0 || !view.narrowed && errorsAbove && !isError
		errorsAbove = isError
		icon, tint := lucide.TriangleAlert(), appPalette().warning
		if isError {
			icon, tint = lucide.CircleAlert(), appPalette().danger
		}
		head := groupHead{title: g.title, count: len(g.findings), icon: icon, tint: tint, open: g.open || view.narrowed, ruled: ruled}
		for _, f := range g.findings {
			head.layers = append(head.layers, f.NodeID)
		}
		if view.narrowed && g.title == notUsingTokens {
			head.action = func() { a.bindSelectionButton(g.findings) }
		}
		a.issueGroup(view, head, func() {
			switch {
			case g.title != notUsingTokens:
				for i, f := range g.findings {
					a.issueRow(view, f, i)
				}
			case view.narrowed:
				for _, row := range literalGroups(g.findings, a.layerTypes(), true) {
					a.propertyRow(view, row)
				}
			default:
				a.valueRows(g.findings)
			}
		})
	}
	a.suggestions(view, advisory, !view.narrowed || len(groups) == 0)
}

// withBoundRows keeps the "Not using tokens" group while other problems remain
// and it has rows that were bound from it, which show as done.
func (a *editorApp) withBoundRows(groups []findingGroup) []findingGroup {
	if len(groups) == 0 || len(a.doneRows(nil)) == 0 || slices.ContainsFunc(groups, func(g findingGroup) bool { return g.title == notUsingTokens }) {
		return groups
	}
	category := issueCategories[slices.IndexFunc(issueCategories, func(c issueCategory) bool { return c.title == notUsingTokens })]
	at := slices.IndexFunc(groups, func(g findingGroup) bool { return !findingIsError(g.findings[0]) })
	if at < 0 {
		at = len(groups)
	}
	return slices.Insert(groups, at, findingGroup{issueCategory: category})
}

// doneRows are the rows bound from the tab whose layers still use the token,
// leaving out those that have a value to bind again.
func (a *editorApp) doneRows(open []literalGroup) []literalGroup {
	return slices.DeleteFunc(slices.Clone(a.issues.bound), func(done literalGroup) bool {
		if slices.ContainsFunc(open, func(g literalGroup) bool { return g.key == done.key }) {
			return true
		}
		return !slices.ContainsFunc(done.layers, func(id string) bool {
			n := a.cv.Doc.FindLocal(id)
			if n == nil {
				return false
			}
			used := false
			ble.MapVariableRefs(n.Value(done.property), func(name string) string {
				used = used || "$"+name == done.token
				return name
			})
			return used
		})
	})
}

// layerTypes looks layers up by id once, as a design can have thousands of
// findings.
func (a *editorApp) layerTypes() func(id string) string {
	types := map[string]string{}
	a.cv.Doc.EachNode(func(n *ble.Node) bool {
		types[n.ID] = n.Type
		return true
	})
	return func(id string) string { return types[id] }
}

type groupHead struct {
	title  string
	count  int
	icon   *ui.SVG
	tint   style.Color
	open   bool // how the group starts
	ruled  bool // under a line
	layers []string
	action func()
}

// issueGroup is a group under its heading, which folds it.
func (a *editorApp) issueGroup(view issueView, head groupHead, body func()) {
	p := appPalette()
	key := head.title
	if view.narrowed {
		key += " (selection)"
	}
	open := head.open != a.issues.toggled[key]
	column := ui.Column().Key("issues-"+key).Style(style.Width(style.Fill), style.Padding(4, 16))
	if head.ruled {
		column.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border))
	}
	column.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(32), style.Gap(8), style.Align(style.Center)).Children(func() {
			chevron, verb := lucide.ChevronRight(), "Show "
			if open {
				chevron, verb = lucide.ChevronDown(), "Hide "
			}
			toggle := components.Button("", components.ButtonGhost).Label(verb+head.title).Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(0), style.Radius(6))
			toggle.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(chevron).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
					components.Icon(head.icon).Style(style.Width(14), style.Height(14), style.TextColor(head.tint))
					components.Text(head.title).Style(style.FontSize(13), style.FontWeight(500), style.MinWidth(0), style.SingleLine(true))
					components.Text(groupedCount(head.count)).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
					ui.Spacer().Style(style.Grow(1))
				})
			})
			toggle.OnClick(func() {
				if a.issues.toggled == nil {
					a.issues.toggled = map[string]bool{}
				}
				a.issues.toggled[key] = !a.issues.toggled[key]
				a.issues.folds++
			})
			if len(head.layers) > 0 {
				toggle.ContextMenu(func(m *ui.Menu) {
					m.Item("Select all").OnClick(act(func() { a.selectIssueLayers(view.narrowed, a.drawnLayers(head.layers)...) }))
				})
			}
			if head.action != nil {
				head.action()
			}
		})
		if open {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Padding(0, 0, 8)).Children(body)
		}
	})
}

// drawnLayers is those of ids that are on the canvas, each once.
func (a *editorApp) drawnLayers(ids []string) []string {
	var drawn []string
	seen := map[string]bool{}
	for _, id := range ids {
		if !seen[id] && a.issueLayer(id) != nil {
			drawn = append(drawn, id)
		}
		seen[id] = true
	}
	return drawn
}

// valueRows lists the values to bind, one row for each value and its token.
func (a *editorApp) valueRows(findings []ble.BindingFinding) {
	rows := literalGroups(findings, a.layerTypes(), false)
	for _, row := range a.doneRows(rows) {
		a.valueRow(row, true)
	}
	for _, row := range rows {
		a.valueRow(row, false)
	}
}

func (a *editorApp) valueRow(row literalGroup, done bool) {
	s := a.cv
	p := appPalette()
	listed := !done && a.issues.listed[row.key]
	detail := countNoun(len(row.layers), row.noun) + " · " + row.label
	label := row.shownValue() + " to " + row.shownToken() + ", " + detail
	ui.Column().Key("token-"+row.key).Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		line := ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(4, 0, 4, 8), style.Radius(6))
		if listed {
			line.Style(style.Background(p.raised))
		}
		chevron := lucide.ChevronRight()
		if listed {
			chevron = lucide.ChevronDown()
		}
		content := func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon(chevron).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(p.muted))
				a.valueGlyph(row)
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					valueToToken(row)
					components.Text(detail).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
				})
			})
		}
		line.Children(func() {
			if done {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(34), style.Align(style.Center)).Children(content)
				ui.Row().Label("Bound "+row.shownToken()).Style(style.Width(52), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
					components.Icon(lucide.Check()).Style(style.Width(14), style.Height(14), style.TextColor(p.success))
				})
				return
			}
			toggle := components.Button("", components.ButtonGhost).Label(label).Style(style.Grow(1), style.MinWidth(0), style.Height(34), style.Padding(0), style.Radius(6))
			toggle.Children(content)
			toggle.OnClick(func() {
				if a.issues.listed == nil {
					a.issues.listed = map[string]bool{}
				}
				a.issues.listed[row.key] = !listed
				a.issues.folds++
			})
			toggle.ContextMenu(func(m *ui.Menu) {
				m.Item("Select all").OnClick(act(func() { a.selectIssueLayers(false, a.drawnLayers(row.layers)...) }))
			})
			components.Button("Bind", components.ButtonOutline).Key("check-bind").Label("Bind "+label).Style(style.NoShrink(true), style.Width(52), style.Height(28), style.Padding(0)).OnClick(func() {
				fixes := map[string]bool{}
				for _, f := range row.findings {
					fixes[f.NodeID+"/"+f.Property] = true
				}
				if _, err := s.WS.BindMatching(func(f ble.BindingFinding) bool { return fixes[f.NodeID+"/"+f.Property] }); err != nil {
					a.showError(err)
					return
				}
				a.issues.bound = append(slices.DeleteFunc(a.issues.bound, func(g literalGroup) bool { return g.key == row.key }), row)
			})
		})
		if listed {
			a.valueLayers(row)
		}
	})
}

// valueLayers lists the first layers of an open token row, each selectable.
func (a *editorApp) valueLayers(row literalGroup) {
	s := a.cv
	p := appPalette()
	selected := map[string]bool{}
	for _, e := range s.SelectionNodes() {
		if s.DocNode(e) != nil {
			selected[e.Node.ID] = true
		}
	}
	for _, id := range row.layers[:min(layersListed, len(row.layers))] {
		keep := func() {
			a.showError(s.WS.KeepValues(slices.DeleteFunc(slices.Clone(row.findings), func(f ble.BindingFinding) bool { return f.NodeID != id })...))
		}
		title := a.layerTitle(id)
		line := ui.Row().Key("layer-"+id).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(0, 4, 0, 28), style.Radius(6))
		if selected[id] {
			line.Style(style.Background(p.subtle))
		}
		line.Children(func() {
			name := components.Button("", components.ButtonGhost).Label("Select "+title).Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(0), style.Radius(6))
			name.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(a.layerGlyph(id)).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.muted))
					components.Text(title).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				})
			})
			name.OnClick(func() { a.selectIssueLayers(false, id) })
			menu := func(m *ui.Menu) { m.Item("Keep as is").OnClick(act(keep)) }
			name.ContextMenu(menu)
			if selected[id] {
				components.IconButton(lucide.Ellipsis(), "Options for "+title, components.IconButtonCompact).Style(style.TextColor(p.muted)).PopoverMenuButton(menu)
			}
		})
	}
	if more := len(row.layers) - layersListed; more > 0 {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 0, 28)).Children(func() {
			components.Text(groupedCount(more)+" more").Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			linkButton("Select all "+groupedCount(len(row.layers)), func() { a.selectIssueLayers(false, a.drawnLayers(row.layers)...) })
		})
	}
}

// linkButton is a small accent-coloured text button.
func linkButton(label string, click func()) {
	link := components.Button("", components.ButtonGhost).Label(label).Style(style.Height(20), style.Padding(0, 4), style.Radius(4))
	link.Children(func() {
		components.Text(label).Style(style.FontSize(12), style.TextColor(appPalette().accent), style.SingleLine(true))
	})
	link.OnClick(click)
}

// valueGlyph shows a row's colour, or what kind of value it is.
func (a *editorApp) valueGlyph(row literalGroup) {
	p := appPalette()
	if ble.PropertyTokenType(row.property) == "color" {
		colorSquare(row.shownValue())
		return
	}
	icon := lucide.MoveHorizontal()
	switch row.property {
	case "cornerRadius":
		icon = lucide.SquareRoundCorner()
	case "fontFamily":
		icon = lucide.Type()
	case "fontWeight":
		icon = lucide.Bold()
	case "fontSize":
		icon = lucide.ALargeSmall()
	case "letterSpacing":
		icon = lucide.CaseSensitive()
	case "lineHeight":
		icon = lucide.MoveVertical()
	}
	components.Icon(icon).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.muted))
}

func colorSquare(value string) {
	colour, _ := render.ParseColor(value)
	ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Radius(4), style.BorderWidth(1), style.BorderColor(appPalette().strong), style.Background(colour))
}

// valueToToken is a literal and the token it should use.
func valueToToken(row literalGroup) {
	p := appPalette()
	ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4), style.Align(style.Center)).Children(func() {
		components.Text(row.shownValue()).Style(style.FontSize(13), style.TextColor(p.muted), style.MinWidth(0), style.SingleLine(true))
		components.Icon(lucide.ArrowRight()).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(p.muted))
		components.Text(row.shownToken()).Style(style.FontSize(13), style.FontWeight(500), style.MinWidth(0), style.SingleLine(true))
	})
}

func (a *editorApp) bindSelectionButton(findings []ble.BindingFinding) {
	fixes := map[string]bool{}
	for _, f := range findings {
		fixes[f.NodeID] = true
	}
	components.Button("Bind all "+groupedCount(connectable(findings)), components.ButtonOutline).Key("check-bind-selection").Style(style.NoShrink(true), style.Height(28), style.Padding(0, 12)).OnClick(func() {
		_, err := a.cv.WS.ConnectTokens(slices.Collect(maps.Keys(fixes))...)
		a.showError(err)
	})
}

// propertyRow is one value of a selected layer and the token it should use.
func (a *editorApp) propertyRow(view issueView, row literalGroup) {
	s := a.cv
	p := appPalette()
	layer := a.layerName(row.layers[0])
	name := layer + " " + row.label
	line := ui.Row().Key("property-"+row.key).Style(style.Width(style.Fill), style.MinHeight(32), style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 0, 8))
	line.ContextMenu(func(m *ui.Menu) {
		m.Item("Keep as is").OnClick(act(func() { a.showError(s.WS.KeepValues(row.findings...)) }))
	})
	line.Children(func() {
		ui.Column().Style(style.Width(84), style.NoShrink(true)).Children(func() {
			components.Text(row.label).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			if len(view.selected) > 1 {
				components.Text(layer).Style(style.FontSize(11), style.TextColor(p.tertiary), style.SingleLine(true))
			}
		})
		if ble.PropertyTokenType(row.property) == "color" {
			colorSquare(row.shownValue())
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { valueToToken(row) })
		bind := components.IconButton(lucide.Link(), "Bind "+name+" to token", components.IconButtonCompact).Key("check-bind").Style(style.NoShrink(true), style.TextColor(p.muted))
		apply := func(token string) {
			// Each finding of the row, such as two sides of a padding, at once.
			s.WS.BeginGesture()
			defer s.WS.EndGesture()
			for _, f := range row.findings {
				a.showError(s.WS.BindToken(f.NodeID, f.Property, token))
			}
		}
		tokens := row.findings[0].SuggestedTokens
		if len(tokens) == 1 {
			bind.OnClick(func() { apply(tokens[0]) })
			return
		}
		bind.PopoverMenuButton(func(m *ui.Menu) {
			for _, token := range tokens {
				m.Item(token).OnClick(act(func() { apply(token) }))
			}
		})
	})
}

// issueText says what is wrong with a finding's layer.
func (a *editorApp) issueText(f ble.BindingFinding) string {
	label := ble.PropertyLabel(f.Property)
	switch f.Kind {
	case ble.FindingMissingToken:
		system := a.systemName()
		if system == "" {
			system = "the design"
		}
		token, _ := f.Value.(string)
		return label + " uses " + tokenName(strings.TrimPrefix(token, "$")) + ", which " + system + " doesn't have."
	case ble.FindingUnresolvedToken:
		return label + ": " + f.Problem
	case ble.FindingUnknownIcon:
		return "Icon can't be drawn: " + f.Problem
	case ble.FindingDetachedInstance:
		return "Copy of " + a.layerName(f.Component) + " that is no longer linked to it."
	case ble.FindingOverflow:
		edges, _ := f.Value.(string)
		return overflowText(edges, a.layerName(f.NodeID))
	case ble.FindingOverlap:
		return "Overlaps " + a.layerName(f.With) + ". Move one clear."
	case ble.FindingBrokenLink:
		return "Links to a frame that isn't in this design."
	}
	return f.Problem
}

// rowGlyph is the icon of a row, level with the first line of its text.
func rowGlyph(icon *ui.SVG) {
	ui.Column().Style(style.NoShrink(true), style.Height(22), style.Justify(style.Center)).Children(func() {
		components.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(appPalette().muted))
	})
}

// issueRow is a finding as its layer, what is wrong with it and what can be
// done.
func (a *editorApp) issueRow(view issueView, f ble.BindingFinding, i int) {
	s := a.cv
	p := appPalette()
	// An overflow is about what spills, more than about the frame.
	layers := []string{f.NodeID}
	if len(f.Spilling) > 0 {
		layers = f.Spilling
	}
	title := a.layerTitle(layers[0])
	if view.narrowed {
		title = a.layerName(layers[0])
	}
	if len(layers) > 1 {
		title += " and " + groupedCount(len(layers)-1) + " more"
	}
	ui.Row().Key("check-"+f.NodeID+"-"+f.Property+"-"+f.Kind+"-"+strconv.Itoa(i)).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start), style.Padding(4, 0, 4, 8)).Children(func() {
		rowGlyph(a.layerGlyph(layers[0]))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			name := components.Button("", components.ButtonGhost).Label("Select "+title).Style(style.Width(style.Fill), style.Height(22), style.Padding(0), style.Justify(style.Start))
			name.Children(func() {
				components.Text(title).Style(style.FontSize(13), style.MinWidth(0), style.SingleLine(true))
			})
			name.OnClick(func() { a.selectIssueLayers(view.narrowed, a.drawnLayers(layers)...) })
			components.Text(a.issueText(f)).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
		})
		if f.Kind == ble.FindingMissingToken || f.Kind == ble.FindingUnresolvedToken {
			a.chooseTokenButton(f, title)
			return
		}
		locate := components.IconButton(lucide.LocateFixed(), "Show "+title+" on the canvas", components.IconButtonCompact).Style(style.NoShrink(true), style.TextColor(p.muted))
		locate.OnClick(func() {
			a.selectIssueLayers(view.narrowed, a.drawnLayers(layers)...)
			s.zoomFitSel()
		})
	})
}

// chooseTokenButton swaps a token the system lacks for one it has.
func (a *editorApp) chooseTokenButton(f ble.BindingFinding, title string) {
	kind := ble.PropertyTokenType(f.Property)
	from, _ := f.Value.(string)
	if kind == "" || a.cv.Doc.FindLocal(f.NodeID) == nil {
		return
	}
	choose := components.Button("Choose…", components.ButtonOutline).Key("check-choose").Label("Choose a token for "+title+" "+ble.PropertyLabel(f.Property)).Style(style.NoShrink(true), style.Height(28), style.Padding(0, 12))
	choose.PopoverMenuButton(func(m *ui.Menu) {
		refs := tokenReferences(a.cv.Doc, kind)
		if len(refs) == 0 {
			m.Item("No applicable tokens").Disabled(true)
		}
		for _, ref := range refs {
			m.Item(ref).OnClick(act(func() { a.showError(a.cv.WS.ChooseToken(f.NodeID, f.Property, from, ref)) }))
		}
	})
}

// suggestions lists what needs judgment: advisory findings and layers that
// could be one component. They are not counted as problems.
func (a *editorApp) suggestions(view issueView, advisory []ble.BindingFinding, ruled bool) {
	count := len(advisory) + len(view.repeats)
	if count == 0 {
		return
	}
	p := appPalette()
	head := groupHead{title: "Suggestions", count: count, icon: lucide.Lightbulb(), tint: p.muted, open: view.narrowed, ruled: ruled}
	for _, f := range advisory {
		head.layers = append(head.layers, f.NodeID)
	}
	a.issueGroup(view, head, func() {
		for _, c := range view.repeats {
			a.repeatRow(c)
		}
		for i, f := range advisory {
			a.issueRow(view, f, i)
		}
	})
}

// repeatRow offers to make one component of layers that repeat.
func (a *editorApp) repeatRow(c ble.ComponentCandidate) {
	p := appPalette()
	ids := make([]string, len(c.Occurrences))
	for i, o := range c.Occurrences {
		ids[i] = o.NodeID
	}
	title := a.layerName(ids[0]) + " repeats " + countNoun(c.Count, "time")
	ui.Row().Key("repeat-"+ids[0]).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start), style.Padding(4, 0, 4, 8)).Children(func() {
		rowGlyph(lucide.Component())
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.Align(style.Start)).Children(func() {
			components.Text(title).Style(style.FontSize(13), style.Width(style.Fill))
			components.Text("Make it a component so a change reaches every copy.").Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
			components.Button("Make component", components.ButtonOutline).Key("check-make-component").Label("Make component: "+title).Style(style.Height(28), style.Padding(0, 12)).OnClick(func() {
				a.showError(a.cv.WS.MakeComponent(ids))
			})
		})
	})
}

// checkedDesign is what the design check found, for the views always on
// screen: the Design tab's error count, the status line's binding error and
// the design settings' count of bound values.
type checkedDesign struct {
	cv             *canvas
	gen            uint64 // cv's layout generation it is for
	ran            bool   // the check ran for gen
	errors         int
	bindingError   string
	bound, unbound int           // values bound to the system, and literals one could bind
	loop           *ui.FrameLoop // runs the check; see checkAfterShown
}

// checkedDesign returns what the check found, and has the check run again
// once the design changed. Until it runs it returns what it found before, or
// nothing for a design it has not checked.
func (a *editorApp) checkedDesign() checkedDesign {
	stale := !a.checked.ran || a.checked.cv != a.cv || a.cv.LayoutGen() != a.checked.gen
	switch {
	case !stale:
	case a.checked.loop == nil:
		a.checkDesign()
	default:
		a.checked.loop.Start()
	}
	if a.checked.cv != a.cv {
		return checkedDesign{}
	}
	return a.checked
}

// checkAfterShown makes the frame loop that runs the design check once a
// frame passes without the layout changing. Checking a large design takes as
// long as laying it out, and opening one, each step of a drag or an agent's
// edit would otherwise wait for both before it shows.
func checkAfterShown(a *editorApp) *ui.FrameLoop {
	var seen *canvas
	var gen uint64
	waited := false
	loop := ui.OnFrame(func(ui.Frame) bool {
		if !waited || seen != a.cv || gen != a.cv.LayoutGen() {
			seen, gen, waited = a.cv, a.cv.LayoutGen(), true
			return true
		}
		waited = false
		before := a.checked
		if after := a.checkDesign(); after.cv != before.cv || after.errors != before.errors || after.bindingError != before.bindingError ||
			after.bound != before.bound || after.unbound != before.unbound {
			changed()
		}
		return false
	})
	loop.Stop()
	return loop
}

// checkDesign runs the check for checkedDesign and returns what it found.
func (a *editorApp) checkDesign() checkedDesign {
	loop := a.checked.loop
	a.checked = checkedDesign{
		cv: a.cv, gen: a.cv.LayoutGen(), ran: true, errors: a.cv.ErrorCount(findingIsError), loop: loop,
		unbound: connectable(a.cv.CheckFindings()),
	}
	if b := a.cv.Doc.Blueline; b != nil && b.DesignSystemAlias != "" {
		a.checked.bound = a.cv.Doc.BoundValues(b.DesignSystemAlias)
	}
	if errors := a.cv.BindingErrors(); len(errors) > 0 {
		a.checked.bindingError = errors[0]
	}
	return a.checked
}
