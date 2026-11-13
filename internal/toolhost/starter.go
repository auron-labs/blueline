package toolhost

import (
	"bytes"
	"maquette/internal/libraries/seed"
	"maquette/internal/mqt"
)

// StarterLibrary parses the bundled starter library. dir is where its relative
// references resolve.
func StarterLibrary(dir string) (*mqt.Document, error) {
	return mqt.Parse(bytes.NewReader(seed.Starter()), dir)
}
