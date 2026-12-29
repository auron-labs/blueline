package editor

// navigator_folders.go: what the sidebar does with a project's folders: make,
// rename and delete them.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// folderMenu is a folder row's menu.
func (w *editorWindow) folderMenu(m *ui.Menu, r navRow) {
	s := r.space
	m.Item("New design").Shortcut(ui.Cmd, ui.KeyN).OnClick(act(func() { w.newProjectDesign(s, r.folder) }))
	m.Item("New art").OnClick(act(func() { w.newProjectArt(s, r.folder) }))
	m.Item("New folder").Shortcut(ui.Cmd|ui.Shift, ui.KeyN).OnClick(act(func() { w.startNewFolder(s, r.folder) }))
	m.Item("Rename").OnClick(act(func() { w.startRenameFolder(r) }))
	m.Item(revealLabel()).OnClick(func() {
		mygo.Shell.ShowItemInFolder(folderRowKey(s.key, r.folder))
	})
	m.Separator()
	m.Item("Delete folder").Danger().OnClick(act(func() { w.askDeleteFolder(s, r.folder) }))
}

// startNewFolder asks for the name of a folder to make in parent, below
// parent's row.
func (w *editorWindow) startNewFolder(s *workspace, parent string) {
	w.revealInSidebar(s.key, parent)
	w.nav.naming.key, w.nav.naming.create, w.nav.folderName = w.nav.reveal, true, ""
}

func (w *editorWindow) startRenameFolder(r navRow) {
	w.nav.naming.key, w.nav.naming.create, w.nav.folderName = r.key, false, path.Base(r.folder)
	changed()
}

// folderNamePopover is the field below a project's or folder's row that names
// a folder.
func (w *editorWindow) folderNamePopover(anchor ui.Element, r navRow) {
	asked := func() bool { return w.nav.naming.key == r.key }
	open := bound(asked, func(v bool) {
		if !v && asked() {
			w.nav.naming.key = ""
		}
	})
	title := live(func() string {
		if w.nav.naming.create {
			return "New folder"
		}
		return "Rename folder"
	})
	namePopover(anchor, open, title, "Folder name", &w.nav.folderName, func(name string) {
		switch {
		case strings.TrimSpace(name) == "", !w.nav.naming.create && strings.TrimSpace(name) == path.Base(r.folder):
		case w.nav.naming.create:
			w.createFolder(r.space, r.folder, name)
		default:
			w.renameFolder(r.space, r.folder, name)
		}
	})
}

// createFolder makes the folder name in parent and shows it.
func (w *editorWindow) createFolder(s *workspace, parent, name string) {
	folder, err := projects.CreateFolder(projects.Project{Name: s.name, Path: s.key}, parent, name)
	if err != nil {
		reportError(err)
		return
	}
	// Listed now, so the tree can scroll to it before the next reading.
	s.scan.folders = append(slices.Clone(s.scan.folders), folder)
	w.revealInSidebar(s.key, folder)
	s.rescanNow()
}

// renameFolder renames a folder of the project of s. Its rows stay open or
// folded as they were.
func (w *editorWindow) renameFolder(s *workspace, folder, name string) {
	// A project with no design open is free for another session.
	if err := w.sh.holdProject(s.key); err != nil {
		reportError(err)
		return
	}
	defer w.sh.letGoOfProject(s.key)
	var open []movableDocument
	for _, app := range s.editors {
		if doc, ok := app.doc.(movableDocument); ok {
			open = append(open, doc)
		}
	}
	renamed, err := renameProjectFolder(projects.Project{Name: s.name, Path: s.key}, folder, name, open)
	if renamed != "" {
		w.sh.prefs.renameRows(folderRowKey(s.key, folder), folderRowKey(s.key, renamed))
		s.moveUnseenChanges(folderRowKey(s.key, folder), folderRowKey(s.key, renamed))
	}
	if err != nil {
		reportError(err)
	}
	s.rescanNow()
}

// renameRows carries whether the folder row at from, and those below it, are
// open over to their keys under to.
func (p *prefs) renameRows(from, to string) {
	for key, open := range maps.Clone(p.NavigatorRows) {
		rest, ok := strings.CutPrefix(key, from)
		if !ok || rest != "" && !strings.HasPrefix(rest, string(filepath.Separator)) {
			continue
		}
		delete(p.NavigatorRows, key)
		p.NavigatorRows[to+rest] = open
	}
	p.save()
}

// askDeleteFolder asks to confirm deleting a folder, naming the designs left
// behind that would lose what they use from it.
func (w *editorWindow) askDeleteFolder(s *workspace, folder string) {
	dependents, err := projects.FolderDependents(projects.Project{Name: s.name, Path: s.key}, folder)
	if err != nil {
		reportError(err)
		return
	}
	asked := &w.nav.deletingFolder
	asked.space, asked.folder, asked.dependents = s, folder, dependents
	changed()
}

// deleteFolderDialog confirms deleting the folder whose row asked.
func (w *editorWindow) deleteFolderDialog() {
	p := palette
	asked := &w.nav.deletingFolder
	open := bound(func() bool { return asked.space != nil }, func(v bool) {
		if !v {
			asked.space = nil
		}
	})
	components.Dialog(open, components.DialogOptions{Label: "Confirm folder deletion"}, func(panel ui.Element) {
		observeChanges(panel)
		s, folder, dependents := asked.space, asked.folder, asked.dependents
		if s == nil {
			return
		}
		deleteConfirmation(panel, open, "Delete "+path.Base(folder)+"?", "Delete folder", func() {
			components.Text("This deletes the folder and everything in it. A final version of each design stays in its version history.").Style(style.TextColor(p.muted), style.FontSize(13))
			if len(dependents) == 0 {
				return
			}
			names := make([]string, len(dependents))
			for i, rel := range dependents {
				names[i] = docpath.Title(rel)
			}
			components.Text("These designs use a design system or images in this folder, and will lose them: "+strings.Join(names, ", ")+".").Style(style.FontSize(13), style.TextColor(p.warning))
		}, func() { w.deleteFolder(s, folder) }).Style(style.Background(p.danger))
	})
}

func (w *editorWindow) deleteFolder(s *workspace, folder string) {
	if err := w.sh.holdProject(s.key); err != nil {
		reportError(err)
		return
	}
	defer w.sh.letGoOfProject(s.key)
	if err := w.sh.deleteProjectFolder(projects.Project{Name: s.name, Path: s.key}, folder); err != nil {
		reportError(err)
	}
	s.rescanNow()
}
