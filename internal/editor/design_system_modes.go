package editor

// design_system_modes.go is the inspector of the system itself: its title, its
// modes and its file.

import (
	"blueline/internal/ble"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// themeMode is a mode of an axis.
type themeMode struct{ axis, mode string }

// modeForm is the mode being added: to an existing axis, or with newAxis to an
// axis still to be named.
type modeForm struct {
	axis, name, copyFrom string
	newAxis              bool
}

func (a *editorApp) openModeForm(axis string) {
	form := &modeForm{axis: axis}
	if axis == "" {
		form.newAxis = true
		if len(a.cv.Doc.Themes) == 0 {
			form.axis = ble.DefaultModeAxis
		}
	} else {
		form.copyFrom = a.cv.Doc.Themes[axis][0]
	}
	a.catalogue.inspector.modeForm = form
}

func (a *editorApp) systemInspector() {
	p := appPalette()
	title := func() string { return a.cv.Doc.DesignSystem().Title }
	path := a.systemPath()
	kind := "Design system"
	if a.cv.Doc.ComponentLibrary() != nil {
		kind = "Component library"
	}
	if path != "" {
		kind += " · " + filepath.Base(path)
	}
	a.inspectorFrame(func() { navIcon(lucide.LibraryBig(), 16) }, title, func() string { return kind }, func(m *ui.Menu) {
		m.Item("Add mode axis").OnClick(act(func() { a.openModeForm("") }))
		if path != "" {
			pathItems(m, path)
		}
	}, func() {
		inspectorBlock("Title", func() {
			a.filledField("system-title", "System title", title, false, commitOnChange, func(value string) error {
				return a.catalogueEdit("Edit system title", "title", func(d *ble.Document) error { d.DesignSystem().Title = value; return nil })
			})
		})
		inspectorBlock("Modes", a.modeList)
		if path == "" {
			return
		}
		inspectorBlock("File", func() {
			inspectorCell("system-file", 28).Style(s.Width(s.Fill)).Children(func() {
				navIcon(lucide.File(), 14)
				components.Text(filepath.Base(path)).Style(s.Font(monoFont), s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			})
			quietAction(lucide.FolderOpen(), "Show in folder", p.muted, func() { mygo.Shell.ShowItemInFolder(path) })
		})
	}, "", nil)
}

// quietAction is a borderless button with an icon before its name.
func quietAction(icon *ui.SVG, label string, color s.Color, run func()) ui.Element {
	button := components.Button("", components.ButtonGhost).Label(label).Style(s.Height(28), s.Padding(0, 8), s.Radius(6), s.AlignSelf(s.Start))
	button.OnClick(run).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(color))
			components.Text(label).Style(s.FontSize(13), s.TextColor(color))
		})
	})
	return button
}

// modeList is each axis with its modes, the first being the default.
func (a *editorApp) modeList() {
	p := appPalette()
	d := a.cv.Doc
	form := a.catalogue.inspector.modeForm
	for _, axis := range slices.Sorted(maps.Keys(d.Themes)) {
		if len(d.Themes[axis]) == 0 {
			continue
		}
		inspectorCaption("Axis")
		a.filledField("axis-name-"+axis, "Axis name "+axis, func() string { return axis }, false, commitOnSubmit, func(value string) error {
			return a.requestThemeRename(themeMode{axis: axis}, value)
		})
		ui.Column().Key("modes-"+axis).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for i, mode := range d.Themes[axis] {
				a.modeRow(themeMode{axis, mode}, i == 0)
			}
		})
		if form != nil && !form.newAxis && form.axis == axis {
			a.modeFormView(form)
		} else {
			quietAction(lucide.Plus(), "Add mode", p.muted, func() { a.openModeForm(axis) }).Label("Add mode to " + axis)
		}
	}
	switch {
	case form != nil && form.newAxis:
		a.modeFormView(form)
	case len(d.Themes) == 0:
		quietAction(lucide.Plus(), "Add mode", p.muted, func() { a.openModeForm("") })
	}
	inspectorCaption("A new mode starts as a copy of the mode you pick. The first mode is the default.")
}

func (a *editorApp) modeRow(m themeMode, isDefault bool) {
	p := appPalette()
	ui.Row().Key("mode-"+m.mode).Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 4, 0, 8), s.Gap(8), s.Align(s.Center), s.Radius(6), s.Background(p.raised)).Children(func() {
		if a.catalogue.inspector.renaming == m {
			done := func() { a.catalogue.inspector.renaming = themeMode{} }
			inlineName("Rename mode "+m.mode, m.mode, func(name string) {
				if err := a.requestThemeRename(m, name); err != nil {
					a.cv.Status = err.Error()
					return
				}
				done()
			}, done)
			return
		}
		components.Text(m.mode).Style(s.FontSize(13), s.MinWidth(0), s.SingleLine(true))
		if isDefault {
			components.Text("Default").Style(s.FontSize(12), s.TextColor(p.muted), s.Padding(0, 6), s.Radius(4), s.BorderWidth(1), s.BorderColor(p.strong))
		}
		ui.Spacer().Style(s.Grow(1))
		components.IconButton(lucide.Ellipsis(), "Options for "+m.axis+" "+m.mode, components.IconButtonCompact).Style(s.TextColor(p.tertiary)).PopoverMenuButton(func(menu *ui.Menu) {
			menu.Item("Rename").OnClick(act(func() { a.catalogue.inspector.renaming = m }))
			menu.Item("Make default").Disabled(isDefault).OnClick(act(func() { a.makeDefaultMode(m) }))
			menu.Item("Remove mode").OnClick(act(func() { a.requestModeRemoval(m) }))
		})
	})
}

func (a *editorApp) modeFormView(form *modeForm) {
	p := appPalette()
	cancel := func() { a.catalogue.inspector.modeForm = nil }
	submit := func() {
		axis, name := strings.TrimSpace(form.axis), strings.TrimSpace(form.name)
		if err := a.catalogueEdit("Add mode", "", func(d *ble.Document) error { return d.CopyThemeMode(axis, form.copyFrom, name) }); err != nil {
			return
		}
		a.catalogue.preview[axis] = name
		a.catalogue.inspector.modeForm = nil
	}
	field := func(label, placeholder string, value *string) *components.TextBoxControl {
		box := components.TextBox(bound(func() string { return *value }, func(v string) { *value = v }), components.TextBoxOptions{}).Label(label).Placeholder(placeholder)
		box.OnSubmit(submit).Style(s.Width(s.Fill), s.Background(p.raised), s.FontSize(13)).OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key != ui.KeyEscape {
				return false
			}
			cancel()
			return true
		})
		return box
	}
	ui.Column().Key("new-mode-form").Style(s.Width(s.Fill), s.Gap(8), s.Padding(8), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
		if form.newAxis {
			inspectorCaption("Axis")
			field("New mode axis", "Axis", &form.axis)
		}
		inspectorCaption("New mode")
		field("New mode name", "Name", &form.name).AutoFocus()
		if !form.newAxis {
			inspectorCaption("Copy values from")
			inspectorSelect("Copy mode", func() string { return form.copyFrom }, a.cv.Doc.Themes[form.axis], func(value string) { form.copyFrom = value })
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			components.Button("Cancel", components.ButtonGhost).OnClick(cancel)
			components.Button("Add mode", components.ButtonSecondary).OnClick(submit)
		})
	})
}

// makeDefaultMode puts the mode first on its axis.
func (a *editorApp) makeDefaultMode(m themeMode) {
	_ = a.catalogueEdit("Set default mode", "", func(d *ble.Document) error {
		values := d.Themes[m.axis]
		index := slices.Index(values, m.mode)
		if index < 0 {
			return errors.New("mode is no longer available")
		}
		d.Themes[m.axis] = append([]string{m.mode}, slices.Delete(slices.Clone(values), index, index+1)...)
		return nil
	})
}

// renameTheme renames the mode, or with an empty mode its axis.
func renameTheme(d *ble.Document, m themeMode, target string) error {
	if m.mode == "" {
		return d.RenameThemeAxis(m.axis, target)
	}
	return d.RenameThemeMode(m.axis, m.mode, target)
}

// themeUses lists the designs of the project that name the mode or axis.
func (a *editorApp) themeUses(m themeMode) ([]toolhost.SystemConsumer, []string, error) {
	consumers, err := appTools.SystemConsumers(a.systemPath())
	if err != nil {
		return nil, nil, err
	}
	return consumers, toolhost.ThemeUses(consumers, m.axis, m.mode), nil
}

func designList(paths []string) string {
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = designName(path)
	}
	return strings.Join(names, ", ")
}

// requestThemeRename renames a mode or axis at once when no other design names
// it, else asks whether to rename it in those designs too.
func (a *editorApp) requestThemeRename(m themeMode, target string) error {
	current := m.mode
	if current == "" {
		current = m.axis
	}
	target = strings.TrimSpace(target)
	if target == current {
		return nil
	}
	if err := renameTheme(a.cv.Doc.Clone(), m, target); err != nil {
		return err
	}
	_, uses, err := a.themeUses(m)
	if err != nil {
		return err
	}
	if len(uses) == 0 {
		return a.renameThemeEverywhere(m, target, false)
	}
	a.catalogue.prompt = &consumerPrompt{
		title:  "Rename " + current + " to " + target + "?",
		detail: "Used in " + designList(uses) + ".",
		note:   "Designs left on the old name no longer follow it.",
		choices: []promptChoice{
			{"Rename in " + textfmt.Count(len(uses), "design", "designs") + " too", func() { _ = a.renameThemeEverywhere(m, target, true) }},
			{"Only in this system", func() { _ = a.renameThemeEverywhere(m, target, false) }},
		},
	}
	return nil
}

// renameThemeEverywhere renames the mode or axis in this system and, when
// inConsumers is set, in the designs that name it.
func (a *editorApp) renameThemeEverywhere(m themeMode, target string, inConsumers bool) error {
	// The designs are read before the edit, while they still resolve the old name.
	var consumers []toolhost.SystemConsumer
	var readErr error
	if inConsumers {
		consumers, _, readErr = a.themeUses(m)
	}
	// Read before the edit: the table's axis may only be the default choice.
	columns := m.mode == "" && a.catalogueMatrixAxis() == m.axis
	err := a.catalogueEdit("Rename "+m.describe(), "", func(d *ble.Document) error { return renameTheme(d, m, target) })
	a.catalogue.prompt = nil
	if err != nil {
		return err
	}
	a.followThemeRename(m, target)
	if columns {
		a.catalogue.matrixAxis = target
	}
	switch {
	case !inConsumers:
	case readErr != nil:
		a.catalogue.prompt = &consumerPrompt{message: "Renamed in this system only: " + readErr.Error(), failed: true}
	default:
		changed, failed := appTools.RenameThemeInConsumers(consumers, m.axis, m.mode, target)
		a.catalogue.prompt = renameOutcome(len(changed), failed)
	}
	return nil
}

func (m themeMode) describe() string {
	if m.mode == "" {
		return "mode axis"
	}
	return "mode"
}

// followThemeRename keeps the catalogue's preview on what was renamed.
func (a *editorApp) followThemeRename(m themeMode, target string) {
	preview := a.catalogue.preview
	if m.mode != "" {
		if preview[m.axis] == m.mode {
			preview[m.axis] = target
		}
		return
	}
	if mode, ok := preview[m.axis]; ok {
		delete(preview, m.axis)
		preview[target] = mode
	}
}

// requestModeRemoval removes a mode at once when no other design names it, else
// shows the designs that do.
func (a *editorApp) requestModeRemoval(m themeMode) {
	_, uses, err := a.themeUses(m)
	if err != nil {
		a.catalogue.prompt = &consumerPrompt{message: err.Error(), failed: true}
		return
	}
	if len(uses) == 0 {
		a.removeMode(m)
		return
	}
	a.catalogue.prompt = &consumerPrompt{
		title:   "Remove " + m.mode + "?",
		detail:  "Still used in " + designList(uses) + ". Those designs will no longer match it.",
		choices: []promptChoice{{"Remove mode", func() { a.removeMode(m) }}},
	}
}

func (a *editorApp) removeMode(m themeMode) {
	err := a.editSystem("Remove mode", "", ble.SystemOp{Op: "removeMode", Axis: m.axis, Name: m.mode})
	if err != nil {
		a.catalogue.prompt = &consumerPrompt{message: "Cannot remove " + m.mode + ": " + strings.TrimPrefix(err.Error(), "operations[0] (removeMode): "), failed: true}
		return
	}
	a.catalogue.prompt = nil
}
