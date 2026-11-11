package editor

import (
	"errors"
	"maps"
	"maquette/internal/errreport"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// systemDocumentDialog is shared by the project and editor creation actions.
type systemDocumentDialog struct {
	open    bool
	busy    bool
	project projects.Project
	title   string
	source  string
	system  *mqt.Document
	modes   mqt.Theme
	err     string
}

func newSystemDocumentDialog(p projects.Project) systemDocumentDialog {
	return systemDocumentDialog{open: true, project: p, title: "Untitled system"}
}

func newDesignUsingSystemDialog(p projects.Project, path string) systemDocumentDialog {
	d := systemDocumentDialog{open: true, project: p, source: path, modes: mqt.Theme{}}
	system, err := mqt.ReadDesignSystem(path)
	if err != nil {
		d.err = err.Error()
		return d
	}
	d.system = system
	d.modes = projects.DefaultModes(system)
	return d
}

func (d *systemDocumentDialog) view(c *ui.Context, create func()) {
	title := "New design system"
	if d.source != "" {
		title = "New design using this system"
	}
	components.Dialog(c, &d.open, components.DialogOptions{Label: title}, func(panel ui.Element) {
		panel.Width(480).Padding(24).Gap(16).Background(appPalette(c).panel)
		components.Text(c, title).FontSize(20).Bold()
		if d.source == "" {
			components.Text(c, "System name")
			components.TextBox(c.Key("system-title"), &d.title, components.TextBoxOptions{}).Label("System name").Disabled(d.busy)
			components.Text(c, "Saved in your project's .maquette folder as a native .lib.mqt document.").Wrap().TextColor(appPalette(c).muted)
		} else if d.system != nil {
			components.Text(c, d.system.DesignSystem().Title)
			components.Text(c, "Choose the design's initial modes. These control the artwork, independently of app appearance.").Wrap().TextColor(appPalette(c).muted)
			for _, axis := range slices.Sorted(maps.Keys(d.system.Themes)) {
				components.Text(c, "Initial "+axis)
				selected := d.modes[axis]
				ui.Select(c.Key("initial-mode-"+axis), &selected, d.system.Themes[axis]).Label("Initial " + axis).Disabled(d.busy).OnChange(func() { d.modes[axis] = selected })
			}
			if len(d.system.Themes) == 0 {
				components.Text(c, "This system has no modes yet.").TextColor(appPalette(c).muted)
			}
		}
		if d.err != "" {
			components.Text(c, d.err).Wrap().TextColor(c.Theme().Danger)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).Disabled(d.busy).OnClick(func() { d.open = false })
			label := "Create system"
			if d.source != "" {
				label = "Create design"
			}
			components.Button(c, label, components.ButtonPrimary).Disabled(d.busy || d.source != "" && d.system == nil).OnClick(create)
		})
	})
}

func (d *systemDocumentDialog) create(win *mygo.Window, open func(string)) {
	if d.busy || win == nil {
		return
	}
	d.busy, d.err = true, ""
	p, title, source, modes := d.project, d.title, d.source, mqt.Theme(maps.Clone(d.modes))
	go func() {
		defer errreport.Recover()
		var path string
		var err error
		if source == "" {
			path, err = projects.CreateProjectDesignSystem(p, title)
		} else {
			path, err = projects.CreateNamedDesignUsingSystem(p, "Untitled", source, modes)
		}
		win.Update(func() {
			d.busy = false
			if err != nil {
				d.err = err.Error()
				return
			}
			d.open = false
			open(path)
		})
	}()
}

func (a *editorApp) systemAssets(c *ui.Context) {
	s := a.cv
	components.Text(c, "DESIGN SYSTEM").FontSize(11).LetterSpacing(.8).TextColor(appPalette(c).muted)
	if s.Doc.DesignSystem() != nil {
		components.Text(c, s.Doc.DesignSystem().Title).Bold()
		components.Button(c, "New design using this system", components.ButtonSecondary).Disabled(a.activeProject() == nil).OnClick(func() {
			if p := a.activeProject(); p != nil && a.doc != nil {
				a.systemDialog = newDesignUsingSystemDialog(*p, a.doc.Path())
			}
		})
		if a.activeProject() == nil {
			components.Text(c, "Import this system into a project to create a project design.").Wrap().TextColor(appPalette(c).muted)
		}
		return
	}
	saved := a.doc != nil && a.doc.Path() != ""
	components.Button(c, "Choose design system", components.ButtonSecondary).Disabled(!saved).OnClick(a.chooseDesignSystem)
	if saved {
		a.suggestProjectSystems(c)
	}
	if !saved {
		components.Text(c, "Save the design before attaching a system.").Wrap().TextColor(appPalette(c).muted)
	}
	if s.Doc.Maquette != nil && s.Doc.Maquette.DesignSystemAlias != "" {
		alias := s.Doc.Maquette.DesignSystemAlias
		label := alias
		if lib := s.Doc.Library(alias); lib != nil && lib.DesignSystem() != nil {
			label = lib.DesignSystem().Title
		}
		components.Text(c, label).Bold()
		components.Button(c, "Open system", components.ButtonSecondary).OnClick(func() {
			a.openNavigationDocument(s.Doc.ImportPath(alias))
		})
		components.Button(c, "Reload system", components.ButtonSecondary).OnClick(a.reloadDesignSystem)
		if lib := s.Doc.Library(alias); lib != nil && lib.DesignSystem() != nil {
			a.systemApplyAssets(c, alias, lib)
		}
		if err := s.Doc.LibErrors()[alias]; err != nil {
			components.Text(c, "System unavailable: "+err.Error()).Wrap().TextColor(c.Theme().Danger)
		}
	}
	if s.LibraryError != "" {
		components.Text(c, s.LibraryError).Wrap().TextColor(c.Theme().Danger)
	}
	if a.systemError != "" {
		components.Text(c, a.systemError).Wrap().TextColor(c.Theme().Danger)
	}
}

// suggestProjectSystems offers a one-click attach for each design system in
// the open design's project that the design is not already attached to.
func (a *editorApp) suggestProjectSystems(c *ui.Context) {
	if a.activeProject() == nil {
		return
	}
	for _, d := range a.nav.designs {
		if !d.System || d.Err != nil || d.Path == a.doc.Path() {
			continue
		}
		path := d.Path
		components.Button(c.Key("attach-"+path), "Attach "+d.Name, components.ButtonPrimary).Tooltip("Attach " + filepath.Base(path)).OnClick(func() { a.attachDesignSystem(path) })
	}
}

func (a *editorApp) chooseDesignSystem() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Choose design system", Filters: []mygo.FileFilter{{Name: "Design systems (.lib.mqt, .lib.pen)", Extensions: []string{"mqt", "pen"}}}})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			a.systemError = err.Error()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	path := paths[0]
	if projects.IsPenDevFile(path) {
		project := a.activeProject()
		if project == nil {
			a.systemError = "Choose a project to import this design system into."
			return
		}
		if path, err = projects.ImportDesign(*project, path); err != nil {
			a.systemError = err.Error()
			return
		}
	}
	a.attachDesignSystem(path)
}

func (a *editorApp) attachDesignSystem(path string) {
	if err := a.cv.WS.AttachDesignSystem(path); err != nil {
		a.systemError = err.Error()
		return
	}
	a.systemError = ""
	a.cv.LibraryError = ""
	a.cv.Status = "Attached " + filepath.Base(path)
}

func (a *editorApp) reloadDesignSystem() {
	a.systemError = ""
	if err := a.cv.ReloadLibraries(); err != nil {
		return
	}
	a.cv.Status = "Design system reloaded"
}
