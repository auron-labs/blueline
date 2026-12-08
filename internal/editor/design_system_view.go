package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"errors"
	"maps"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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

func (d *systemDocumentDialog) view(create func()) {
	open := bound(func() bool { return d.open }, func(v bool) { d.open = v })
	busy := live(func() bool { return d.busy })
	// The panel is built each time the dialog opens, so it reads the dialog as it was made.
	components.Dialog(open, components.DialogOptions{Label: "New design system"}, func(panel ui.Element) {
		title := "New design system"
		if d.source != "" {
			title = "New design using this system"
		}
		observeChanges(panel).Label(title).Style(s.Width(480), s.Padding(24), s.Gap(16), s.Background(appPalette().panel))
		components.Text(title).Style(s.FontSize(20), s.FontWeight(s.Bold))
		if d.source == "" {
			components.Text("System name")
			components.TextBox(bound(func() string { return d.title }, func(v string) { d.title = v }), components.TextBoxOptions{}).Label("System name").Disabled(busy)
			components.Text("Saved in your project's .blueline folder as a native .lib.ble document.").Style(s.TextColor(appPalette().muted))
		} else if d.system != nil {
			components.Text(d.system.DesignSystem().Title)
			components.Text("Choose the design's initial modes. These control the artwork, independently of app appearance.").Style(s.TextColor(appPalette().muted))
			for _, axis := range slices.Sorted(maps.Keys(d.system.Themes)) {
				components.Text("Initial " + axis)
				selected := bound(func() string { return d.modes[axis] }, func(v string) { d.modes[axis] = v })
				ui.Select(selected, d.system.Themes[axis]).Key("initial-mode-" + axis).Label("Initial " + axis).Disabled(busy)
			}
			if len(d.system.Themes) == 0 {
				components.Text("This system has no modes yet.").Style(s.TextColor(appPalette().muted))
			}
		}
		ui.Show(live(func() bool { return d.err != "" }), func() {
			ui.Text(live(func() string { return d.err })).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			components.Button("Cancel", components.ButtonSecondary).Disabled(busy).OnClick(func() { d.open = false })
			label := "Create system"
			if d.source != "" {
				label = "Create design"
			}
			components.Button(label, components.ButtonPrimary).Disabled(live(func() bool { return d.busy || d.source != "" && d.system == nil })).OnClick(create)
		})
	})
}

func (d *systemDocumentDialog) create(win *mygo.Window, open func(string)) {
	if d.busy || win == nil {
		return
	}
	d.busy, d.err = true, ""
	p, title, source, modes := d.project, d.title, d.source, maps.Clone(d.modes)
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("systemDocumentDialog.create", "editor")
		var path string
		var err error
		if source == "" {
			path, err = projects.CreateProjectDesignSystem(p, title)
		} else {
			path, err = projects.CreateNamedDesignUsingSystem(p, "Untitled", source, modes)
		}
		update(win, func() {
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
