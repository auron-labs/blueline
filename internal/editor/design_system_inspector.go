package editor

// design_system_inspector.go is the panel right of the catalogue, which edits
// what is selected there, or the system itself while nothing is: the selection,
// the panel's frame and the fields every kind of selection has.

import (
	"blueline/internal/ble"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// catalogueKind is what a catalogue selection names.
type catalogueKind int

const (
	kindSystem catalogueKind = iota // nothing selected
	kindToken
	kindTextStyle
	kindComponent
)

// catalogueSelection is the token, text style or component the inspector edits,
// by name or, for a component, id.
type catalogueSelection struct {
	kind catalogueKind
	name string
}

// inspectorState is what the inspector is in the middle of doing with the
// selection; selecting something else drops it.
type inspectorState struct {
	byMode   bool      // a number or text token shows a value for each mode
	newGroup bool      // the group is being named rather than chosen
	modeForm *modeForm // the mode being added
	renaming themeMode // the mode being renamed
}

// selectItem makes the inspector edit the item.
func (a *editorApp) selectItem(kind catalogueKind, name string) {
	// Choosing anything but the token being renamed drops the name being typed.
	if n := a.catalogue.naming; n != nil && (!n.renaming || kind != kindToken || n.source != name) {
		a.catalogue.naming = nil
	}
	a.catalogue.selected = catalogueSelection{kind, name}
	a.catalogue.inspector = inspectorState{byMode: kind == kindToken && a.tokenVaries(name)}
}

// selection is what the inspector edits: the selected item while the system
// still has it, else the system.
func (a *editorApp) selection() catalogueSelection {
	d := a.cv.Doc
	sel := a.catalogue.selected
	found := false
	switch sel.kind {
	case kindSystem:
	case kindToken:
		found = d.Variables[sel.name] != nil && d.DesignSystem().Tokens[sel.name].RenamedTo == ""
	case kindTextStyle:
		_, found = d.DesignSystem().TextStyles[sel.name]
	case kindComponent:
		found = d.Reusable(sel.name) != nil
	}
	if !found {
		return catalogueSelection{}
	}
	return sel
}

// selected follows whether the item is the one the inspector edits.
func (a *editorApp) selected(kind catalogueKind, name string) func() bool {
	return live(func() bool { return a.catalogue.selected == catalogueSelection{kind, name} })
}

// selectableCard is a catalogue card that selects its item, outlined while it
// is selected.
func (a *editorApp) selectableCard(kind catalogueKind, name, label string, body func()) {
	p := appPalette()
	selected := a.selected(kind, name)
	card := components.Button("", components.ButtonGhost).Key(name).Label(label).Selected(selected).
		Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(16), s.Radius(8), s.Background(p.panel), s.TextAlign(s.Start), s.BorderWidth(1), s.BorderColor(p.border),
			s.Checked(s.Background(p.panel), s.TextColor(p.text), s.BorderColor(p.accent)))
	card.OnClick(func() { a.selectItem(kind, name) })
	card.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(10)).Children(body)
	})
}

// catalogueInspector is the panel right of the catalogue.
func (a *editorApp) catalogueInspector() {
	p := appPalette()
	ui.Column().Key("catalogue-inspector").Style(s.Width(live(func() float32 { return inspectorSize.width(appPrefs.InspectorWidth) })), s.MinWidth(inspectorSize.min), s.Height(s.Fill), s.Background(p.bg), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.border)).Children(func() {
		resizeHandle("catalogue-inspector-resize", "Resize inspector", inspectorSize, &appPrefs.InspectorWidth, false, nil)
		ui.DynamicOn(live(a.inspectorKey), func(string) { a.inspectorBody() })
	})
}

// inspectorKey identifies what the inspector shows apart from the values in its
// fields, which follow the system without the panel being made again.
func (a *editorApp) inspectorKey() string {
	d := a.cv.Doc
	sel := a.selection()
	var b strings.Builder
	fmt.Fprintf(&b, "%v|%v|%v|%s|%+v|%p|%t", sel, d.Themes, a.catalogueTheme(), a.catalogueMatrixAxis(), a.catalogue.inspector, a.catalogue.prompt, d.ComponentLibrary() != nil)
	switch sel.kind {
	case kindSystem:
		b.WriteString(a.systemPath())
	case kindToken:
		fmt.Fprintf(&b, "%s|%s|%t|%q", d.Variables[sel.name].Type, d.DesignSystem().Tokens[sel.name].Unit, a.tokenVaries(sel.name), a.groupNames(sel))
	case kindTextStyle, kindComponent:
		fmt.Fprintf(&b, "%q", a.groupNames(sel))
	}
	return b.String()
}

func (a *editorApp) inspectorBody() {
	switch sel := a.selection(); sel.kind {
	case kindSystem:
		a.systemInspector()
	case kindToken:
		a.tokenInspector(sel.name)
	case kindTextStyle:
		a.textStyleInspector(sel.name)
	case kindComponent:
		a.componentInspector(sel.name)
	}
}

// inspectorFrame lays out a selection's header, its blocks, and at the bottom
// any question still to answer and the action that deletes it.
func (a *editorApp) inspectorFrame(icon func(), title, subtitle func() string, menu func(*ui.Menu), blocks func(), remove string, onRemove func()) {
	p := appPalette()
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 16, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Width(32), s.Height(32), s.NoShrink(true), s.Radius(6), s.Background(p.raised), s.Align(s.Center), s.Justify(s.Center)).Children(icon)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(live(title)).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
			ui.Text(live(subtitle)).Style(s.FontSize(12), s.TextColor(p.tertiary), s.SingleLine(true))
		})
		components.IconButton(lucide.Ellipsis(), "More options", components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.Radius(6), s.TextColor(p.muted)).PopoverMenuButton(menu)
	})
	ui.ScrollView().Key("inspector-scroll").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(16), s.Gap(16)).Children(blocks)
	if a.catalogue.prompt != nil || remove != "" {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 16, 16), s.Gap(12), s.Align(s.Start)).Children(func() {
			a.consumerPromptView()
			if remove == "" {
				return
			}
			components.Button("", components.ButtonGhost).Label(remove).Style(s.Height(28), s.Padding(0, 8), s.Radius(6)).OnClick(onRemove).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					components.Icon(lucide.Trash()).Style(s.Width(14), s.Height(14), s.TextColor(p.danger))
					components.Text(remove).Style(s.FontSize(13), s.TextColor(p.danger))
				})
			})
		})
	}
}

// inspectorBlock is a part of the inspector below a divider, with its heading.
func inspectorBlock(title string, body func()) {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(appPalette().border))
	ui.Column().Key("block-"+title).Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(8)).Children(func() {
		components.Text(title).Style(s.FontSize(13), s.FontWeight(500))
		body()
	})
}

// inspectorCaption names a field or explains a block.
func inspectorCaption(text string) {
	components.Text(text).Style(s.FontSize(12), s.TextColor(appPalette().tertiary))
}

// filledField is a catalogue field drawn as the inspector's fields are.
func (a *editorApp) filledField(key, label string, source func() string, multiline bool, when fieldCommit, set func(string) error) ui.Element {
	p := appPalette()
	return a.catalogueField(key, label, source, multiline, when, set).Style(s.Background(p.raised), s.BorderColor(p.raised), s.Radius(6), s.FontSize(13))
}

// editSystem applies one structured edit of the system as an undo step.
func (a *editorApp) editSystem(label, key string, op ble.SystemOp) error {
	return a.catalogueEdit(label, key, func(d *ble.Document) error { return d.ApplySystemOps([]ble.SystemOp{op}) })
}

// itemMetadata is the group and usage notes of the selection.
func (a *editorApp) itemMetadata(sel catalogueSelection) (group, note string) {
	system := a.cv.Doc.DesignSystem()
	switch sel.kind {
	case kindSystem:
	case kindToken:
		m := system.Tokens[sel.name]
		return m.Group, m.Description
	case kindTextStyle:
		m := system.TextStyles[sel.name]
		return m.Group, m.Description
	case kindComponent:
		m := system.Components[sel.name]
		return m.Group, m.Description
	}
	return "", ""
}

// setItemMetadata writes the group or usage notes of the selection; nil keeps
// what is there.
func (a *editorApp) setItemMetadata(sel catalogueSelection, label string, group, note *string) error {
	op := ble.SystemOp{Name: sel.name, Group: group, Description: note}
	switch sel.kind {
	case kindSystem:
		return nil
	case kindToken:
		op.Op = "setToken"
	case kindTextStyle:
		op.Op = "setTextStyle"
	case kindComponent:
		op = ble.SystemOp{Op: "setComponentNote", Component: sel.name, Group: group, Text: note}
	}
	return a.editSystem(label, fmt.Sprint("metadata-", label, sel.kind, sel.name), op)
}

// groupNames are the groups the selection could move between: those of the
// other colours, other tokens, text styles or components.
func (a *editorApp) groupNames(sel catalogueSelection) []string {
	d := a.cv.Doc
	system := d.DesignSystem()
	groups := map[string]bool{}
	switch sel.kind {
	case kindSystem:
	case kindToken:
		color := d.Variables[sel.name].Type == "color"
		for name, variable := range d.Variables {
			if variable != nil && (variable.Type == "color") == color {
				groups[system.Tokens[name].Group] = true
			}
		}
	case kindTextStyle:
		for _, style := range system.TextStyles {
			groups[style.Group] = true
		}
	case kindComponent:
		for _, component := range d.Components() {
			groups[system.Components[component.ID].Group] = true
		}
	}
	delete(groups, "")
	return slices.Sorted(maps.Keys(groups))
}

const (
	noGroup  = "Ungrouped"
	newGroup = "New group…"
)

// groupAndNotes are the blocks every item ends with.
func (a *editorApp) groupAndNotes(sel catalogueSelection) {
	inspectorBlock("Group", func() {
		setGroup := func(group string) { _ = a.setItemMetadata(sel, "Edit group", &group, nil) }
		if a.catalogue.inspector.newGroup {
			done := func() { a.catalogue.inspector.newGroup = false }
			inlineName("New group name", "", func(name string) {
				if name = strings.TrimSpace(name); name != "" {
					setGroup(name)
				}
				done()
			}, done)
			return
		}
		options := append(append([]string{noGroup}, a.groupNames(sel)...), newGroup)
		current := func() string {
			if group, _ := a.itemMetadata(sel); group != "" {
				return group
			}
			return noGroup
		}
		inspectorSelect("Group "+sel.name, current, options, func(choice string) {
			switch choice {
			case newGroup:
				a.catalogue.inspector.newGroup = true
			case noGroup:
				setGroup("")
			default:
				setGroup(choice)
			}
		})
	})
	inspectorBlock("Usage notes", func() {
		a.filledField(fmt.Sprint("note-", sel.kind, sel.name), "Usage notes "+sel.name, func() string { _, note := a.itemMetadata(sel); return note }, true, commitOnChange, func(value string) error {
			return a.setItemMetadata(sel, "Edit usage notes", nil, &value)
		})
	})
}

// inspectorSelect is a choice drawn as the inspector's fields are.
func inspectorSelect(label string, value func() string, options []string, set func(string)) {
	p := appPalette()
	choiceSelect(label, value, options, set, 0).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(28), s.Background(p.raised), s.BorderColor(p.raised), s.FontSize(13))
}

// inlineName is a field for a name typed in place of what it names, which has
// the focus: Enter submits it and Escape cancels.
func inlineName(label, name string, submit func(string), cancel func()) {
	text := ui.NewSignal(name)
	nameField(label, text, func() { submit(text.Peek()) }, cancel)
}

// nameField is inlineName's field over a name kept elsewhere.
func nameField(label string, text *ui.Signal[string], submit, cancel func()) ui.Element {
	p := appPalette()
	field := components.TextBox(text, components.TextBoxOptions{}).Label(label).Placeholder("Name")
	field.OnSubmit(submit).AutoFocus().
		Style(s.Width(s.Fill), s.MinWidth(0), s.Background(p.raised), s.FontSize(13)).
		OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				cancel()
				return true
			}
			// Kept from a table's row, which would take the focus to the next.
			return ev.Key == ui.KeyUp || ev.Key == ui.KeyDown
		})
	return field.Element
}
