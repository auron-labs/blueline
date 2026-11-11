package tools

import (
	"bytes"
	_ "embed"
	"maquette/internal/mqt"
)

//go:embed assets/starter.lib.mqt
var starterKit []byte

// StarterLibrary parses the bundled starter kit, a small redistributable design
// library. dir is where its relative references resolve.
func StarterLibrary(dir string) (*mqt.Document, error) {
	return mqt.Parse(bytes.NewReader(starterKit), dir)
}
