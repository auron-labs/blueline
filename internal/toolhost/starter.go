package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/libraries/seed"
	"bytes"
)

// StarterLibrary parses the bundled shadcn starter library. dir is where its relative
// references resolve.
func StarterLibrary(dir string) (*ble.Document, error) {
	return ble.Parse(bytes.NewReader(seed.Shadcn.Document()), dir)
}
