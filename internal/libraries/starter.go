package libraries

import (
	"blueline/internal/atomicfile"
	"blueline/internal/libraries/seed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// InstallStarter copies a bundled starter library into the store under its
// fixed id. It never replaces an installed copy, which the user may have
// edited: it returns that one with installed false.
func (s Store) InstallStarter(starter seed.Starter) (lib Library, installed bool, err error) {
	dir := s.dir(starter.ID)
	if _, statErr := os.Stat(dir); statErr == nil {
		lib, _, err = s.Read(starter.ID)
		if err != nil {
			return Library{}, false, fmt.Errorf("the starter library folder %s is unreadable: %w", dir, err)
		}
		return lib, false, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return Library{}, false, fmt.Errorf("check starter library folder: %w", statErr)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Library{}, false, fmt.Errorf("create starter library folder: %w", err)
	}
	if err := atomicfile.WriteFile(filepath.Join(dir, starter.FileName), starter.Document(), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return Library{}, false, err
	}
	lib, _, err = s.Read(starter.ID)
	if err != nil {
		_ = os.RemoveAll(dir)
		return Library{}, false, err
	}
	return lib, true, nil
}

// StarterInstalled reports whether the store holds the starter library.
func (s Store) StarterInstalled(starter seed.Starter) bool {
	_, err := os.Stat(s.dir(starter.ID))
	return err == nil
}
