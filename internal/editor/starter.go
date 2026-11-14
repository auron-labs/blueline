package editor

// starter.go merges the bundled starter library (toolhost.StarterLibrary) into a
// document on demand.

import (
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/toolhost"
	"strings"
)

// insertStarterKit copies the bundled starter library's modes, variables and
// components into the open document, skipping components whose ids already
// exist, so instances can be placed immediately. Undoable.
func (s *canvas) insertStarterKit() {
	kit, err := toolhost.StarterLibrary(s.Doc.Dir())
	if err != nil {
		s.Status = "starter kit: " + err.Error()
		return
	}
	var added int
	var notes []string
	err = s.WS.Edit("Insert starter kit", func(d *mqt.Document) error {
		before := len(d.Children)
		var err error
		notes, err = d.MergeClipDefs(kit.Children, kit.Variables, nil, nil, kit.Themes, kit.Dir())
		added = len(d.Children) - before
		return err
	})
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.Status = fmt.Sprintf("Starter kit: %d component(s) added", added)
	if len(notes) > 0 {
		s.Status += "; " + strings.Join(notes, "; ")
	}
}
