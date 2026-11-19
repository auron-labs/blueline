package session

// image_prune.go: removing the stored images no design uses any more.

import (
	"blueline/internal/errreport"
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// PruneImages deletes the stored images in dir that no design there refers to
// and returns what it deleted, by file name, so an undo that brings a layer
// back can store the image again (see Session.KeepPruned). open holds the
// serialized designs that are open there, whose unsaved edits may refer to
// images the files on disk do not.
func PruneImages(dir string, open ...[]byte) (map[string][]byte, error) {
	entries, err := os.ReadDir(filepath.Join(dir, imageStoreDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	unused := map[string]bool{}
	for _, e := range entries {
		if storedImageName.MatchString(e.Name()) {
			unused[e.Name()] = true
		}
	}
	if len(unused) == 0 {
		return nil, nil
	}
	designs, err := filepath.Glob(filepath.Join(dir, "*.ble"))
	if err != nil {
		return nil, err
	}
	docs := slices.Clone(open)
	for _, file := range designs {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err // an unread design might use anything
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
	var errs []error
	removed := map[string][]byte{}
	for name := range unused {
		file := filepath.Join(dir, imageStoreDir, name)
		data, err := os.ReadFile(file)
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
		errreport.Capture(err)
		return
	}
	for name, data := range s.pruned {
		if !bytes.Contains(doc, []byte(name)) {
			continue
		}
		file := filepath.Join(s.Doc.Dir(), imageStoreDir, name)
		err := os.MkdirAll(filepath.Dir(file), 0o755)
		if err == nil {
			err = os.WriteFile(file, data, 0o644)
		}
		if err != nil {
			errreport.Capture(err)
			continue
		}
		delete(s.pruned, name)
	}
}
