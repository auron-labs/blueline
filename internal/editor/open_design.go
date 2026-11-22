package editor

import (
	"blueline/internal/projects"
	"errors"

	"github.com/egoist/mygo"
)

// designFileTypes are the files the open and import dialogs offer: native
// designs and pen.dev designs.
var designFileTypes = []mygo.FileFilter{{Name: "Designs (.ble, .pen)", Extensions: []string{"ble", "pen"}}}

// openDesignFile opens a design in an editor window. A pen.dev .pen file is
// imported into project first, because only .ble files open directly.
func openDesignFile(project *projects.Project, path string) error {
	if projects.IsPenDevFile(path) {
		if project == nil {
			return errors.New("Choose a project to import this .pen design into.")
		}
		if err := holdProject(canonicalProject(*project)); err != nil {
			return err
		}
		imported, err := projects.ImportDesign(*project, path)
		if err != nil {
			letGoOfProject(canonicalProject(*project))
			return err
		}
		path = imported
	}
	key, _ := tabKeyFor(path)
	if err := holdProject(key); err != nil {
		return err
	}
	if _, err := docs.Open(path); err != nil {
		letGoOfProject(key)
		return err
	}
	appWindow.leaveHome()
	return nil
}

// openDesignDialog asks for a design and opens it, importing it into project
// when it is a .pen file. Cancelling is not an error.
func openDesignDialog(parent *mygo.Window, project *projects.Project) error {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: "Open design", Filters: designFileTypes})
	if errors.Is(err, mygo.ErrCanceled) || (err == nil && len(paths) == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	return openDesignFile(project, paths[0])
}
