package editor

// navigator_menu.go: what the sidebar's rows do, by click and by menu.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// showDesign shows the design of s: app's when it is open, else the one at
// path, which it opens.
func (w *editorWindow) showDesign(s *workspace, app *editorApp, path string) {
	s.unseenReply = false
	s.remember()
	if app != nil {
		app.doc.Select()
	} else if _, err := w.sh.openProjectDesign(path); err != nil {
		reportError(err)
		return
	}
	w.leaveHome()
}

// showDesignFile opens the design at path, of any project, and shows it.
func (w *editorWindow) showDesignFile(path string) {
	if _, err := w.sh.openProjectDesign(path); err != nil {
		reportError(err)
		return
	}
	// Its project's agent reply, if any, is now in view.
	if s := w.active(); s != nil {
		s.unseenReply = false
	}
	w.leaveHome()
}

// rowEditor is the editor of a design row's design, opening the design behind
// the one shown when it is closed. It reports the failure and returns nil when
// it does not open.
func rowEditor(r navRow) *editorApp {
	if r.app != nil {
		return r.app
	}
	opened, err := r.space.window.sh.OpenDesign(r.path)
	if err != nil {
		reportError(err)
		return nil
	}
	return r.space.openEditor(opened)
}

func (w *editorWindow) designMenu(m *ui.Menu, r navRow) {
	m.Item("Rename…").OnClick(act(func() { w.startRename(r) }))
	if !inBrowser {
		m.Item("Move…").Disabled(r.path == "").OnClick(act(func() { moveDesign(r) }))
	}
	m.Item("Delete…").Disabled(r.path == "").OnClick(act(func() { w.nav.deleting = r.path }))
	m.Separator()
	pathItems(m, r.path)
	// Imports, exports and presenting work on the design shown. They are here
	// as well as in the inspector, which can be hidden.
	if r.app != nil && r.app == w.editor() {
		m.Separator()
		m.Submenu("Import…", r.app.importMenu)
		m.Submenu("Export…", r.app.exportMenu)
		commandItem(m, "Present", "present", r.app.cv).Disabled(r.app.showsCatalogue())
	}
	if r.app != nil {
		m.Separator()
		m.Item("Close").OnClick(act(r.app.doc.Close))
	}
	if r.space.key == "" {
		w.closeOthersItem(m, r.space)
	}
}

// pathItems reveal the file or folder at path and copy its path.
func pathItems(m *ui.Menu, path string) {
	m.Item(revealLabel()).Disabled(path == "").OnClick(func() {
		mygo.Shell.ShowItemInFolder(path)
	})
	m.Item("Copy path").Disabled(path == "").OnClick(func() {
		mygo.Clipboard.WriteText(path)
	})
}

func (w *editorWindow) closeOthersItem(m *ui.Menu, keep *workspace) {
	m.Item("Close other projects").Disabled(len(w.spaces) < 2).OnClick(act(func() {
		for _, other := range slices.Clone(w.spaces) {
			if other != keep {
				w.closeProject(other)
			}
		}
	}))
}

func (w *editorWindow) projectMenu(m *ui.Menu, s *workspace) {
	missing := s.scan.missing
	// with runs do with the project as it is registered now.
	with := func(do func(projects.Project)) func() {
		return act(func() {
			if p, ok := w.registeredProject(s.key); ok {
				do(p)
			}
		})
	}
	m.Item("New design").Shortcut(ui.Cmd, ui.KeyN).Disabled(missing).OnClick(act(func() { w.newProjectDesign(s, "") }))
	m.Item("New art").Disabled(missing).OnClick(act(func() { w.newProjectArt(s, "") }))
	m.Item("New folder").Shortcut(ui.Cmd|ui.Shift, ui.KeyN).Disabled(missing).OnClick(act(func() { w.startNewFolder(s, "") }))
	m.Item("Open design…").Disabled(missing).OnClick(with(func(p projects.Project) {
		if err := w.sh.openDesignDialog(w.win, &p); err != nil {
			reportError(err)
		}
	}))
	m.Item("Import design…").Disabled(missing).OnClick(with(w.importDesign))
	m.Item("New design system…").Disabled(missing).OnClick(with(func(p projects.Project) {
		w.dash.systemDialog = newSystemDocumentDialog(p)
	}))
	m.Separator()
	m.Item("Libraries…").Disabled(missing).OnClick(with(func(p projects.Project) {
		w.dash.libsOpen, w.dash.libsProject = true, p
		w.dash.projectLibs.refresh(p, true)
	}))
	m.Item("Project settings…").OnClick(with(w.dash.openProjectSettings))
	if missing && !inBrowser {
		m.Item("Locate folder…").OnClick(with(func(p projects.Project) { w.dash.relocateProject(p.Path) }))
	}
	m.Separator()
	pathItems(m, s.key)
	m.Separator()
	m.Item("Close project").OnClick(act(func() { w.closeProject(s) }))
	w.closeOthersItem(m, s)
}

// registeredProject is the registered project at key, read again for Home,
// whose dialogs edit it.
func (w *editorWindow) registeredProject(key string) (projects.Project, bool) {
	d := w.dash
	d.reload()
	i := slices.IndexFunc(d.projects, func(p projects.Project) bool { return canonicalProject(p) == key })
	if i < 0 {
		reportError(errors.New("the project is no longer in your projects"))
		return projects.Project{}, false
	}
	return d.projects[i], true
}

// currentFolder is the project folder new designs and folders go in: that of
// the sidebar row with the focus, else that of the design shown. It reports
// false when neither is in a project.
func (w *editorWindow) currentFolder() (*workspace, string, bool) {
	if w.nav.focused != "" && w.nav.focusedOn == w.page() && w.sh.prefs.navigatorShown() {
		rows := navigatorRows(w.spaces, w.sh.prefs.rowExpanded, w.nav.search())
		i := slices.IndexFunc(rows, func(r navRow) bool { return r.key == w.nav.focused })
		if i >= 0 && rows[i].space.key != "" {
			return rows[i].space, rows[i].folder, true
		}
	}
	if app := w.editor(); app != nil && app.space.key != "" {
		return app.space, projects.ParentFolder(app.space.designRel(app)), true
	}
	return nil, "", false
}

// newDesign adds a design to the current folder, or outside every project
// starts an untitled one.
func (w *editorWindow) newDesign() {
	if s, folder, ok := w.currentFolder(); ok {
		w.newProjectDesign(s, folder)
		return
	}
	inBackground(nil, "editorWindow.newDesign", func() func() {
		w.sh.docs.New()
		return nil
	})
}

// newProjectDesign adds an empty design to a folder of the project of s and
// shows it.
func (w *editorWindow) newProjectDesign(s *workspace, folder string) {
	w.newProjectFile(s, folder, projects.CreateDesignIn)
}

// newProjectArt adds an art file with one empty artboard, as newProjectDesign
// adds a design.
func (w *editorWindow) newProjectArt(s *workspace, folder string) {
	w.newProjectFile(s, folder, func(p projects.Project, folder, name string) (string, error) {
		return projects.CreateArt(p, folder, name, "")
	})
}

func (w *editorWindow) newProjectFile(s *workspace, folder string, create func(p projects.Project, folder, name string) (string, error)) {
	w.nav.query = "" // the search would hide it
	project := projects.Project{Name: s.name, Path: s.key}
	inBackground(onWindow(w.win), "editorWindow.newProjectFile", func() func() {
		path, err := create(project, folder, "Untitled")
		return func() {
			if err != nil {
				reportError(err)
				return
			}
			s.rescanNow()
			w.showDesign(s, nil, path)
		}
	})
}

// moveDesign asks for the folder to move a design's file to.
func moveDesign(r navRow) {
	app := rowEditor(r)
	if app == nil {
		return
	}
	doc, ok := app.doc.(movableDocument)
	if !ok {
		return
	}
	if err := doc.MoveTo(""); err != nil && !errors.Is(err, mygo.ErrCanceled) {
		reportError(err)
	}
	r.space.rescanNow()
}

// startRename asks for a design's new name. An unsaved draft is named by
// saving it.
func (w *editorWindow) startRename(r navRow) {
	if r.path == "" {
		if err := r.app.doc.Rename(""); err != nil && !errors.Is(err, mygo.ErrCanceled) {
			reportError(err)
		}
		return
	}
	w.nav.renaming, w.nav.renameName, w.nav.renameInHeader = r.path, filepath.Base(r.path), r.inHeader
	changed()
}

// renamePopover is the field, below a design's row or its name in the header,
// that renames its file.
func (w *editorWindow) renamePopover(anchor ui.Element, r navRow) {
	asked := func() bool { return r.path != "" && w.nav.renaming == r.path && w.nav.renameInHeader == r.inHeader }
	renaming := bound(asked, func(open bool) {
		if !open && asked() {
			w.nav.renaming = ""
		}
	})
	namePopover(anchor, renaming, func() string { return "Rename file" }, "File name", &w.nav.renameName, func(name string) {
		if app := rowEditor(r); app != nil {
			reportError(renameDesign(app.doc, name))
			r.space.rescanNow()
		}
	})
}

// namePopover is a field below anchor, open while open is, that submits the
// name typed into it and closes.
func namePopover(anchor ui.Element, open *ui.Signal[bool], title func() string, label string, name *string, submit func(string)) {
	p := palette
	components.Popover(anchor, open, func(panel ui.Element) {
		observeChanges(panel)
		panel.Style(style.Width(280), style.Padding(8), style.Gap(6), style.Background(p.raised)).Children(func() {
			ui.Text(title).Style(style.FontSize(11), style.TextColor(p.muted))
			text := bound(func() string { return *name }, func(v string) { *name = v })
			ui.TextInput(text).OnSubmit(func() {
				typed := *name
				open.Set(false)
				submit(typed)
			}).Key("name").Style(style.Width(style.Fill)).Label(label).AutoFocus()
		})
	})
}

// renameDesign renames the design's file to name, keeping the .ble extension.
func renameDesign(doc documentHandle, name string) error {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	target, err := projects.DesignRenameTarget(doc.Path(), name)
	if err != nil || target == doc.Path() {
		return err
	}
	_, err = renameOpenDesign(doc, filepath.Base(target))
	return err
}

// deleteDesignDialog confirms deleting the file of the design whose row asked.
func (w *editorWindow) deleteDesignDialog() {
	p := palette
	open := bound(func() bool { return w.nav.deleting != "" }, func(v bool) {
		if !v {
			w.nav.deleting = ""
		}
	})
	components.Dialog(open, components.DialogOptions{Label: "Confirm design deletion"}, func(panel ui.Element) {
		observeChanges(panel)
		path := w.nav.deleting
		if path == "" {
			return
		}
		consequence := "This deletes the file from the project. A final version stays in its version history."
		if docpath.IsArt(path) {
			consequence = "Designs that place its artwork will not open until you restore it. A final version stays in its version history."
		}
		deleteConfirmation(panel, open, "Delete "+filepath.Base(path)+"?", "Delete file", func() {
			components.Text(consequence).Style(style.TextColor(p.muted), style.FontSize(13))
		}, func() {
			if err := w.sh.deleteDesignFile(path); err != nil {
				reportError(err)
			}
			for _, s := range w.spaces {
				s.rescanNow()
			}
		})
	})
}

// deleteConfirmation fills a dialog's panel: title, what body says, then
// Cancel and the button, returned, that does it.
func deleteConfirmation(panel ui.Element, open *ui.Signal[bool], title, action string, body, confirm func()) ui.Element {
	var button ui.Element
	p := palette
	panel.Style(style.Width(440), style.Padding(28), style.Gap(16), style.Background(p.panel), style.Radius(12))
	panel.Children(func() {
		components.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(20))
		body()
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(10)).Children(func() {
			components.Button("Cancel", components.ButtonSecondary).OnClick(func() { open.Set(false) })
			button = components.Button(action, components.ButtonPrimary).OnClick(func() {
				open.Set(false)
				confirm()
			})
		})
	})
	return button
}

// deleteDesignFile deletes a design's file as the agent's delete_design tool
// does.
func (sh *shell) deleteDesignFile(path string) error {
	// A design that is not open has its project free for another session.
	key, _ := workspaceFor(path)
	if err := sh.holdProject(key); err != nil {
		return err
	}
	defer sh.letGoOfProject(key)
	return sh.openDesigns().Delete(path)
}
