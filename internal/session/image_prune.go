package session

// image_prune.go: removing the stored images no design uses any more.

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/undostore"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

// PruneImages deletes the stored images in dir that no design there, or in the
// rest of its project, refers to and returns what it deleted, by file name, so an undo that brings a layer
// back can store the image again (see Session.KeepPruned). Images that the
// undo history kept for a design there refers to are in use. open holds the
// serialized designs that are open there, whose unsaved edits may refer to
// images the files on disk do not.
func PruneImages(dir string, open ...[]byte) (map[string][]byte, error) {
	entries, err := os.ReadDir(filepath.Join(dir, imageStoreDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil //nolint:nilnil // no store means nothing to prune
	}
	if err != nil {
		return nil, fmt.Errorf("list stored images: %w", err)
	}
	unused := map[string]bool{}
	for _, e := range entries {
		if storedImageName.MatchString(e.Name()) {
			unused[e.Name()] = true
		}
	}
	if len(unused) == 0 {
		return nil, nil //nolint:nilnil // nothing unused is a result, not a failure
	}
	designs, err := designsReaching(dir)
	if err != nil {
		return nil, fmt.Errorf("list designs: %w", err)
	}
	docs := slices.Clone(open)
	for _, file := range designs {
		data, err := os.ReadFile(file) //nolint:gosec // G304: file comes from the design folder's own glob
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err) // an unread design might use anything
		}
		docs = append(docs, data)
	}
	for _, data := range docs {
		for name := range unused {
			if bytes.Contains(data, []byte(name)) {
				delete(unused, name)
			}
		}
	}
	// The undo history is read last: a save writes its index before the file
	// replaces the design, so a step that needs an image is in an index by the
	// time the file that no longer shows it has been read. It is read only for
	// what is still unused.
	if len(unused) > 0 {
		keepUndoImages(designs, unused)
	}
	var errs []error
	removed := map[string][]byte{}
	for name := range unused {
		file := filepath.Join(dir, imageStoreDir, name)
		data, err := os.ReadFile(file) //nolint:gosec // G304: file is a content hash inside the document's own store
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		removed[name] = data
	}
	return removed, errors.Join(errs...)
}

// designsReaching lists the designs that may use the images stored beside dir:
// those in dir, and every design of its project, as one may name a file in
// another folder.
func designsReaching(dir string) ([]string, error) {
	designs, err := filepath.Glob(filepath.Join(dir, "*.ble"))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	// Found from dir as given, then resolved: .blueline may be a symlink to a
	// folder of another name.
	project, ok := ble.EnclosingDesignDir(dir)
	if !ok {
		return designs, nil
	}
	if project, err = filepath.EvalSymlinks(project); err != nil {
		return nil, fmt.Errorf("resolve design folder: %w", err)
	}
	err = filepath.WalkDir(project, func(file string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.EqualFold(filepath.Ext(file), ".ble") {
			designs = append(designs, file)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", project, err)
	}
	slices.Sort(designs)
	return slices.Compact(designs), nil
}

// keepUndoImages removes from unused the images that the saved undo history of
// any of designs refers to. History that cannot be read keeps nothing: it
// cannot be undone to, and must not stop images being pruned.
func keepUndoImages(designs []string, unused map[string]bool) {
	store, err := history.DefaultStore()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "keepUndoImages", "session", fmt.Errorf("undo history: %w", err))
		return
	}
	for _, file := range designs {
		undoDir, err := store.UndoDir(file)
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "keepUndoImages", "session", fmt.Errorf("undo history: %w", err))
			continue
		}
		names, err := undostore.Images(undoDir)
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "keepUndoImages", "session", fmt.Errorf("undo history: %w", err))
			continue
		}
		for name := range names {
			delete(unused, name)
		}
		if len(unused) == 0 {
			return
		}
	}
}

// KeepPruned remembers images PruneImages deleted while this design's undo
// history may still bring back a layer that uses them.
func (s *Session) KeepPruned(removed map[string][]byte) {
	if s.pruned == nil {
		s.pruned = map[string][]byte{}
	}
	maps.Copy(s.pruned, removed)
}

// restorePruned stores again the pruned images the design uses once more,
// after an undo or redo.
func (s *Session) restorePruned() {
	if len(s.pruned) == 0 {
		return
	}
	doc, err := s.Doc.Bytes()
	if err != nil {
		errorreport.Capture(err, "Session.restorePruned", "session")
		return
	}
	for name, data := range s.pruned {
		if !bytes.Contains(doc, []byte(name)) {
			continue
		}
		file := filepath.Join(s.Doc.Dir(), imageStoreDir, name)
		err := os.MkdirAll(filepath.Dir(file), 0o755) //nolint:gosec // G301: the image store is meant to be readable
		if err == nil {
			err = os.WriteFile(file, data, 0o644) //nolint:gosec // G306: stored images are meant to be readable
		}
		if err != nil {
			errorreport.Capture(err, "Session.restorePruned", "session")
			continue
		}
		delete(s.pruned, name)
	}
}
