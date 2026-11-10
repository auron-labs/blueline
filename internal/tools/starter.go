package tools

import (
	"bytes"
	_ "embed"

	"penpoc/internal/pen"
)

//go:embed assets/starter.lib.pen
var starterKit []byte

// StarterLibrary parses the bundled starter kit, a small redistributable design
// library. dir is where its relative references resolve.
func StarterLibrary(dir string) (*pen.Document, error) {
	return pen.Parse(bytes.NewReader(starterKit), dir)
}
