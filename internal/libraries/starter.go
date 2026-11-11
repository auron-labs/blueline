package libraries

import (
	"errors"
	"fmt"
	"maquette/internal/appdata"
	"maquette/internal/libraries/seed"
	"os"
	"path/filepath"
)

// InstallStarter copies the bundled starter library into the store under its
// fixed id. It never replaces an installed copy, which the user may have
// edited: it returns that one with installed false.
func (s Store) InstallStarter() (lib Library, installed bool, err error) {
	dir := s.dir(seed.StarterID)
	if _, statErr := os.Stat(dir); statErr == nil {
		lib, _, err = s.Read(seed.StarterID)
		if err != nil {
			return Library{}, false, fmt.Errorf("the starter library folder %s is unreadable: %w", dir, err)
		}
		return lib, false, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return Library{}, false, statErr
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Library{}, false, err
	}
	if err := appdata.WriteFileAtomic(filepath.Join(dir, seed.FileName), seed.Starter(), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return Library{}, false, err
	}
	lib, _, err = s.Read(seed.StarterID)
	if err != nil {
		_ = os.RemoveAll(dir)
		return Library{}, false, err
	}
	return lib, true, nil
}

// StarterInstalled reports whether the store holds the starter library.
func (s Store) StarterInstalled() bool {
	_, err := os.Stat(s.dir(seed.StarterID))
	return err == nil
}
