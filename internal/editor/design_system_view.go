package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"errors"
	"maps"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// systemDocumentDialog is shared by the project and editor creation actions.
type systemDocumentDialog struct {
	open    bool
	busy    bool
	project projects.Project
	title   string
	source  string
	system  *ble.Document
	modes   ble.Theme
	err     string
}

func newSystemDocumentDialog(p projects.Project) systemDocumentDialog {
	return systemDocumentDialog{open: true, project: p, title: "Untitled system"}
}

func newDesignUsingSystemDialog(p projects.Project, path string) systemDocumentDialog {
	d := systemDocumentDialog{open: true, project: p, source: path, modes: ble.Theme{}}
	system, err := ble.ReadDesignSystem(path)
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
			components.Text(c, "Saved in your project's .blueline folder as a native .lib.ble document.").Wrap().TextColor(appPalette(c).muted)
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
	p, title, source, modes := d.project, d.title, d.source, ble.Theme(maps.Clone(d.modes))
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("systemDocumentDialog.create", "editor")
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

// systemAssets is the head of the Assets panel: actions on the design's
// system and the tokens of a linked system.
func (a *editorApp) systemAssets(c *ui.Context) {
	s := a.cv
	if s.Doc.DesignSystem() != nil && a.doc != nil {
		a.systemActions(c, a.doc.Path(), false)
	} else if s.Doc.Blueline != nil && s.Doc.Blueline.DesignSystemAlias != "" {
		alias := s.Doc.Blueline.DesignSystemAlias
		a.systemActions(c, s.Doc.ImportPath(alias), true)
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

// systemActions opens or reloads the system a design links to, and starts a
// design that uses the system at path.
func (a *editorApp) systemActions(c *ui.Context, path string, linked bool) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		if linked {
			components.Button(c, "Open system", components.ButtonSecondary).Height(28).Grow(1).OnClick(func() { a.openNavigationDocument(path) })
		}
		project := a.activeProject()
		components.Button(c, "New design", components.ButtonSecondary).Height(28).Grow(1).Disabled(project == nil).OnClick(func() {
			a.systemDialog = newDesignUsingSystemDialog(*project, path)
		})
		if linked {
			components.IconButton(c, lucide.RefreshCw(), "Reload system", components.IconButtonPlain).Size(28, 28).Border(1, appPalette(c).border).OnClick(a.reloadDesignSystem)
		}
	})
}

func (a *editorApp) chooseDesignSystem() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Choose design system", Filters: []mygo.FileFilter{{Name: "Design systems (.lib.ble, .lib.pen)", Extensions: []string{"ble", "pen"}}}})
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
