package editor

import (
	"blueline/internal/penimport"
	"blueline/internal/projects"
	"blueline/internal/repair"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/auron-labs/mygo"
)

// designFileTypes are the files the open and import dialogs offer: native
// designs and pen.dev designs.
var designFileTypes = []mygo.FileFilter{{Name: "Designs (.ble, .pen)", Extensions: []string{"ble", "pen"}}}

// openDesignFile opens a design in an editor window. A pen.dev .pen file is
// imported into project first, because only .ble files open directly.
func openDesignFile(project *projects.Project, path string) error {
	if penimport.IsPenFile(path) {
		if project == nil {
			return errors.New("choose a project to import this .pen design into")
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
	key, _ := workspaceFor(path)
	if err := holdProject(key); err != nil {
		return err
	}
	if _, err := docs.Open(path); err != nil {
		if err = offerRepair(path, err); err == nil {
			_, err = docs.Open(path)
		}
		if err != nil {
			letGoOfProject(key)
			return fmt.Errorf("open design %s: %w", path, err)
		}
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
		return fmt.Errorf("open designs: %w", err)
	}
	return openDesignFile(project, paths[0])
}

// offerRepair asks to fix a design that failed to open with openErr because
// its strings hold unescaped quotes. It returns nil once the file is repaired,
// else openErr, or why the repair could not be written. The caller holds the
// design's project, so the repair does not take it again.
func offerRepair(path string, openErr error) error {
	res, err := repair.Plan(path)
	if err != nil || res.Status != repair.StatusRepairable {
		return openErr
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: mygo.FocusedWindow(), Type: mygo.MessageWarning, Title: "Blueline",
		Message: fmt.Sprintf("Repair %s?", filepath.Base(path)),
		Detail: fmt.Sprintf("It can't be opened because %d quotation mark(s) in its text aren't escaped. "+
			"Blueline can escape them and keep a copy of the original beside it.", res.Escaped),
		Buttons: []string{"Repair", "Cancel"}, DefaultButton: 0, CancelButton: 1,
	})
	if err != nil || answer.Button != 0 {
		return openErr
	}
	if err := repair.Write(res, time.Now()); err != nil {
		return fmt.Errorf("repair %s: %w", filepath.Base(path), err)
	}
	return nil
}
