package editor

// project_folders.go: renaming and deleting a folder of a project's designs
// while some of them may be open.

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo"
)

// movableDocument is an open design that can move its own file, as a
// *mygo.Document does.
type movableDocument interface {
	Path() string
	State() mygo.DocumentState
	Save() error
	MoveTo(dir string) error
}

// renameProjectFolder renames a folder of p's designs. Open designs, given in
// open, follow their files, as do version history and implementation links.
// Main thread only.
func renameProjectFolder[D movableDocument](p projects.Project, folder, name string, open []D) error {
	// The references are rewritten on disk, so nothing may be newer in memory.
	for _, doc := range open {
		if p.Contains(doc.Path()) && doc.State().Edited {
			if err := doc.Save(); err != nil {
				return fmt.Errorf("save %s before renaming the folder: %w", filepath.Base(doc.Path()), err)
			}
		}
	}
	renamed, moves, err := projects.RenameFolder(p, folder, name)
	if renamed == "" {
		return err
	}
	errs := []error{err, implementation.Rename(p.Path, folder, renamed)}
	store, err := historyStore()
	errs = append(errs, err)
	for _, move := range moves {
		if store != nil {
			errs = append(errs, store.Move(move.From, move.To))
		}
		i := slices.IndexFunc(open, func(doc D) bool {
			return ble.CanonicalDocumentPath(doc.Path()) == ble.CanonicalDocumentPath(move.From)
		})
		if i >= 0 {
			errs = append(errs, followMovedFile(open[i], move.To))
		}
	}
	return errors.Join(errs...)
}

// followMovedFile points doc at to, where its file already is. A document only
// moves its own file, so the file goes back for the document to move it.
func followMovedFile(doc movableDocument, to string) error {
	from := doc.Path()
	if err := os.MkdirAll(filepath.Dir(from), 0o750); err != nil {
		return fmt.Errorf("follow %s: %w", to, err)
	}
	if err := os.Rename(to, from); err != nil {
		return fmt.Errorf("follow %s: %w", to, err)
	}
	if err := doc.MoveTo(filepath.Dir(to)); err != nil {
		return errors.Join(fmt.Errorf("follow %s: %w", to, err), os.Rename(from, to))
	}
	removeEmptyFolders(filepath.Dir(from))
	return nil
}

// removeEmptyFolders removes dir and the folders above it that hold nothing;
// removing the first that holds something fails and ends the walk.
func removeEmptyFolders(dir string) {
	if os.Remove(dir) == nil {
		removeEmptyFolders(filepath.Dir(dir))
	}
}

// deleteProjectFolder deletes a folder of p's designs and everything in it,
// once the person has confirmed. As when one design is deleted, each keeps a
// final version, unsaved edits included, in its history, and the design closes.
// Main thread only.
func deleteProjectFolder(p projects.Project, folder string) error {
	files, err := projects.FolderDesigns(p, folder)
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := currentDesign(file)
		if err != nil {
			return fmt.Errorf("keep a final version of %s: %w", filepath.Base(file), err)
		}
		recordVersion(file, data, history.BeforeDelete)
	}
	for _, file := range files {
		closeProjectDesign(file)
	}
	return projects.DeleteFolder(p, folder)
}

// currentDesign is the design at path as its open editor has it, else as saved.
func currentDesign(path string) ([]byte, error) {
	want := ble.CanonicalDocumentPath(path)
	for _, app := range allEditors() {
		if ble.CanonicalDocumentPath(app.doc.Path()) == want {
			return app.cv.Doc.Bytes()
		}
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: a design of the project
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	return data, nil
}
