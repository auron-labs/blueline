package session

// image_prune.go: removing the stored images no design uses any more.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// PruneImages deletes the stored images in dir that no design there refers to.
// open holds the serialized designs that are open there, whose unsaved edits
// may refer to images the files on disk do not.
func PruneImages(dir string, open ...[]byte) error {
	entries, err := os.ReadDir(filepath.Join(dir, imageStoreDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	unused := map[string]bool{}
	for _, e := range entries {
		if storedImageName.MatchString(e.Name()) {
			unused[e.Name()] = true
		}
	}
	if len(unused) == 0 {
		return nil
	}
	designs, err := filepath.Glob(filepath.Join(dir, "*.ble"))
	if err != nil {
		return err
	}
	docs := slices.Clone(open)
	for _, file := range designs {
		data, err := os.ReadFile(file)
		if err != nil {
			return err // an unread design might use anything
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
	for name := range unused {
		if err := os.Remove(filepath.Join(dir, imageStoreDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
