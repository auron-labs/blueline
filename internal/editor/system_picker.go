package editor

// system_picker.go: choosing the design's system: the picker, the confirmation
// of a switch, and attaching, switching and detaching.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries/looks"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// systemChoice is a design system to use: the file at path, or a starter look
// still to be copied into the project.
type systemChoice struct{ path, look string }

// systemPickerState is the picker's popover and the switch awaiting
// confirmation.
type systemPickerState struct {
	open      bool
	query     string
	pending   systemChoice
	pendingIn *canvas // the design the pending switch was chosen for
}

// pendingChoice is the system awaiting the person's Switch, or nothing.
func (a *editorApp) pendingChoice() systemChoice {
	if current, _ := a.linkedSystem(); current == "" || a.systemPicker.pendingIn != a.cv {
		return systemChoice{}
	}
	return a.systemPicker.pending
}

// useDesignSystem attaches the chosen system to a design that has none. A
// design that has one is shown what switching would change first.
func (a *editorApp) useDesignSystem(choice systemChoice) {
	a.systemPicker.open, a.systemError = false, ""
	current, _ := a.linkedSystem()
	switch {
	case current == "":
		a.applyDesignSystem(choice)
	case choice.look == "" && docpath.Canonical(choice.path) == current:
		a.systemPicker.pending = systemChoice{}
	default:
		a.systemPicker.pending, a.systemPicker.pendingIn = choice, a.cv
		// Show where it is confirmed.
		a.inspectorTab, a.inspectorSettings, a.cv.showInspector = "Properties", false, true
		a.cv.Sel = nil
		collapsedSections["Design system"] = false
	}
}

// applyDesignSystem makes the chosen system the design's, copying a starter
// look into the project first.
func (a *editorApp) applyDesignSystem(choice systemChoice) {
	a.systemPicker.pending = systemChoice{}
	_, previous := a.linkedSystem()
	path := choice.path
	if choice.look != "" {
		var err error
		if path, err = a.copyLook(choice.look); err != nil {
			a.systemError = err.Error()
			return
		}
	}
	change, err := a.cv.WS.ChangeDesignSystem(path)
	if err != nil {
		if choice.look != "" {
			err = errors.Join(err, os.Remove(path))
			if a.space != nil {
				a.space.rescanNow()
			}
		}
		a.systemError = err.Error()
		return
	}
	a.systemError = ""
	a.cv.LibraryError = ""
	_, name := a.linkedSystem()
	switch {
	case previous != "":
		a.cv.Status = "Switched to " + name
	case change.Attached > 0:
		a.cv.Status = fmt.Sprintf("Attached %s and bound %s", name, textfmt.Count(change.Attached, "value", "values"))
	default:
		a.cv.Status = "Attached " + name
	}
}

// lookToCopy is the starter look named name and the project it would be
// copied into.
func (a *editorApp) lookToCopy(name string) (looks.Look, projects.Project, error) {
	look, ok := looks.Lookup(name)
	project := a.activeProject()
	if !ok || project == nil {
		return looks.Look{}, projects.Project{}, errors.New("choose a project to copy this starter look into")
	}
	return look, *project, nil
}

// copyLook writes the starter look named name into the project.
func (a *editorApp) copyLook(name string) (string, error) {
	look, project, err := a.lookToCopy(name)
	if err != nil {
		return "", err
	}
	path, err := projects.CreateProjectDesignSystem(project, look.Name, look.Document())
	if err != nil {
		return "", fmt.Errorf("copy the %s starter look: %w", look.Name, err)
	}
	if a.space != nil {
		a.space.rescanNow()
	}
	return path, nil
}

// detachDesignSystem leaves every value looking as it does, as plain values.
func (a *editorApp) detachDesignSystem() {
	a.systemPicker.open, a.systemPicker.pending = false, systemChoice{}
	_, name := a.linkedSystem()
	change, err := a.cv.WS.ChangeDesignSystem("")
	if err != nil {
		a.systemError = err.Error()
		return
	}
	a.systemError = ""
	a.cv.LibraryError = ""
	a.cv.Status = "Detached " + name
	if change.Scripts > 0 {
		a.cv.Status += ". " + textfmt.Count(change.Scripts, "script layer", "script layers") + " became ordinary layers"
	}
}

// systemPlan is what confirming a switch would do.
type systemPlan struct {
	name   string // the system switched to
	copyTo string // the file a starter look is copied to; "" for a project's system
	change ble.SystemChange
}

func (a *editorApp) planDesignSystem(choice systemChoice) (systemPlan, error) {
	var plan systemPlan
	var system *ble.Document
	path := choice.path
	if choice.look != "" {
		look, project, err := a.lookToCopy(choice.look)
		if err != nil {
			return plan, err
		}
		if path, err = projects.NextDesignSystemPath(project, look.Name); err != nil {
			return plan, fmt.Errorf("copy the %s starter look: %w", look.Name, err)
		}
		system, plan.copyTo = look.Document(), filepath.Base(path)
	} else {
		var err error
		if system, err = ble.ReadDesignSystem(path); err != nil {
			return plan, err
		}
	}
	change, err := a.cv.WS.PlanDesignSystem(system, path)
	if err != nil {
		return plan, err
	}
	plan.name, plan.change = system.DesignSystem().Title, change
	return plan, nil
}

// lines are what the confirmation says will happen, leaving the system current.
func (p systemPlan) lines(current string) []string {
	c := p.change
	lines := []string{fmt.Sprintf("%s of %s %s a %s token by name and %s to it.",
		textfmt.Thousands(c.Moved), textfmt.Count(c.Bound, "bound value", "bound values"), textfmt.Plural(c.Moved, "matches", "match"), p.name, textfmt.Plural(c.Moved, "moves", "move"))}
	if c.Plain > 0 {
		lines = append(lines, textfmt.Thousands(c.Plain)+textfmt.Plural(c.Plain,
			" has no match. It keeps its current look as a plain value.",
			" have no match. They keep their current look as plain values."))
	}
	if missing := c.Bound - c.Moved - c.Plain; missing > 0 {
		lines = append(lines, textfmt.Thousands(missing)+textfmt.Plural(missing,
			" uses a token that is already missing and stays as it is.",
			" use tokens that are already missing and stay as they are."))
	}
	if c.Linked > 0 {
		lines = append(lines, textfmt.Count(c.Linked, "component instance", "component instances")+textfmt.Plural(c.Linked, " has no match and stays", " have no match and stay")+" linked to "+current+".")
	}
	if c.Scripts > 0 {
		lines = append(lines, textfmt.Count(c.Scripts, "script layer", "script layers")+textfmt.Plural(c.Scripts, " becomes an ordinary layer to keep its look.", " become ordinary layers to keep their look."))
	}
	if p.copyTo != "" {
		return append(lines, fmt.Sprintf("%s is copied to .blueline/%s. %s stays in the project.", p.name, p.copyTo, current))
	}
	return append(lines, current+" stays in the project.")
}

// systemConfirmation says what switching would change; nothing changes until
// Switch.
func (a *editorApp) systemConfirmation(choice systemChoice) {
	// The counts follow edits made while it waits.
	ui.DynamicOn(live(a.designStateKey), func(designStateKey) {
		p := appPalette()
		_, current := a.linkedSystem()
		plan, err := a.planDesignSystem(choice)
		ui.Column().Key("switch-system").Style(style.Width(style.Fill), style.Padding(12), style.Gap(8), style.Radius(6), style.BorderWidth(1), style.BorderColor(p.border)).Children(func() {
			if err != nil {
				components.Text(err.Error()).Style(style.FontSize(12), style.TextColor(p.danger), style.Width(style.Fill))
			} else {
				components.Text("Switch "+a.designName()+" to "+plan.name+"?").Style(style.FontSize(13), style.FontWeight(500), style.Width(style.Fill))
				for _, line := range plan.lines(current) {
					components.Text(line).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
				}
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Justify(style.End)).Children(func() {
				components.Button("Cancel", components.ButtonOutline).Style(style.Height(28), style.Padding(0, 12)).OnClick(func() { a.systemPicker.pending = systemChoice{} })
				components.Button("Switch", components.ButtonPrimary).Disabled(err != nil).Style(style.Height(28), style.Padding(0, 12)).OnClick(func() { a.applyDesignSystem(choice) })
			})
		})
	})
}

// projectSystem is a design system of the project the picker offers.
type projectSystem struct {
	name, path string
	uses       int // the designs attached to it
}

func (a *editorApp) projectSystems(query string) []projectSystem {
	if a.activeProject() == nil {
		return nil
	}
	uses := map[string]int{}
	for _, d := range a.nav.designs {
		if !d.System && d.Uses != "" {
			uses[docpath.Canonical(d.Uses)]++
		}
	}
	var systems []projectSystem
	for _, d := range a.nav.designs {
		if d.System && !d.Library && d.Err == nil && d.Path != a.doc.Path() && matchesQuery(d.Name, strings.TrimSpace(query)) {
			systems = append(systems, projectSystem{d.Name, d.Path, uses[docpath.Canonical(d.Path)]})
		}
	}
	return systems
}

// systemPickerPopover lists the project's systems and the starter looks beside
// the inspector.
func (a *editorApp) systemPickerPopover(anchor ui.Element, open *ui.Signal[bool], linked string) {
	popover(anchor, open, func(panel ui.Element) {
		p := appPalette()
		panel.Style(style.Width(256), style.Padding(8), style.Gap(4), style.Background(p.panel))
		query := bound(func() string { return a.systemPicker.query }, func(v string) { a.systemPicker.query = v })
		components.TextBox(query, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Placeholder("Search systems").Label("Search systems").AutoFocus().
			Style(style.Width(style.Fill), style.Height(28), style.FontSize(13), style.Background(p.raised), style.BorderWidth(1), style.BorderColor(p.raised))
		ui.ScrollView().Style(style.Width(style.Fill), style.Shrink(1), style.Gap(2)).Children(func() {
			ui.DynamicOn(live(func() string { return a.systemPicker.query }), func(query string) {
				a.systemPickerChoices(query, linked)
			})
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.NoShrink(true), style.Margin(4, 0), style.Background(p.border))
			pickerRow("Browse…", lucide.FolderOpen, p.text, func() {
				open.Set(false)
				a.chooseDesignSystem()
			}, nil)
			pickerRow("New system from code…", lucide.Code, p.text, func() {
				open.Set(false)
				a.designSystemFromCode()
			}, nil)
			if linked != "" {
				pickerRow("Detach system", lucide.Unlink, p.danger, func() {
					open.Set(false)
					a.detachDesignSystem()
				}, nil)
			}
		})
	}, ui.Placement{Side: ui.SideLeft, Offset: 24})
}

func (a *editorApp) systemPickerChoices(query, linked string) {
	p := appPalette()
	heading := func(title, note string) {
		ui.Row().Style(style.Width(style.Fill), style.Padding(8, 8, 2), style.Gap(8)).Children(func() {
			components.Text(title).Style(style.FontSize(12), style.TextColor(p.tertiary), style.Grow(1), style.SingleLine(true))
			if note != "" {
				components.Text(note).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true))
			}
		})
	}
	if systems := a.projectSystems(query); len(systems) > 0 {
		heading("In this project", "")
		for _, system := range systems {
			current := docpath.Canonical(system.path) == linked
			row := pickerRow(system.name, lucide.Palette, p.text, func() { a.useDesignSystem(systemChoice{path: system.path}) }, func() {
				components.Text(textfmt.Count(system.uses, "design", "designs")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
				if current {
					components.Icon(lucide.Check()).Style(style.Width(14), style.Height(14), style.TextColor(p.accent))
				}
			})
			row.Key(system.path).AccessSelected(func() bool { return current })
			if current {
				row.Style(style.Background(p.raised))
			}
		}
	}
	// A look is copied into the project.
	if a.activeProject() == nil {
		return
	}
	headed := false
	for _, look := range looks.All() {
		if !matchesQuery(look.Name, strings.TrimSpace(query)) {
			continue
		}
		if !headed {
			heading("Starter looks", "Copied into .blueline")
			headed = true
		}
		pickerRow(look.Name, lucide.Palette, p.text, func() { a.useDesignSystem(systemChoice{look: look.Name}) }, func() {
			components.Text(look.Kind).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
		}).Key("look-" + look.Name)
	}
}

// pickerRow is one choice of the picker.
func pickerRow(label string, icon func() *ui.SVG, ink style.Color, choose func(), trailing func()) ui.Element {
	row := components.Button("", components.ButtonGhost).Label(label).Style(style.Width(style.Fill), style.Height(30), style.NoShrink(true), style.Padding(0, 8), style.Radius(6))
	row.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Icon(icon()).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(ink))
			components.Text(label).Style(style.FontSize(13), style.TextColor(ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if trailing != nil {
				trailing()
			}
		})
	})
	row.OnClick(choose)
	return row
}

// designSystemFromCode readies the agent to build a system from the project's
// code.
func (a *editorApp) designSystemFromCode() {
	a.cv.showLayers, a.sidebarTab = true, "Agent"
	a.chooseSkill(designSystemSkill)
	if p := a.panel(); p.prompt == "" {
		p.prompt = systemFromCodePrompt
	}
}
