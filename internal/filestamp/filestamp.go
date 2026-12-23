// Package filestamp tells whether a file has changed, by its size and
// modification time.
package filestamp

import (
	"fmt"
	"os"
)

// Stamp is a file as it was when stamped. Stamps of one path are equal while
// the file is unchanged.
type Stamp struct {
	Path        string
	mtime, size int64
	exists      bool
}

// Of is the file at path as it is now. A file that cannot be read about is
// stamped as absent.
func Of(path string) Stamp {
	s, _ := Stat(path)
	return s
}

// Stat is Of for a caller that needs to know why the file is absent.
func Stat(path string) (Stamp, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Stamp{Path: path}, fmt.Errorf("stamp file: %w", err)
	}
	return Stamp{path, fi.ModTime().UnixNano(), fi.Size(), true}, nil
}

// Current reports whether the file is still as it was stamped.
func (s Stamp) Current() bool { return Of(s.Path) == s }
