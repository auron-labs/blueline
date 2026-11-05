package editor

// starter.go: the bundled starter kit — a small redistributable design
// library (LIB-04) merged into a document on demand.

import (
	"bytes"
	_ "embed"
	"fmt"

	"penpoc/internal/pen"
)

//go:embed assets/starter.lib.pen
var starterKit []byte

// starterLibrary parses the bundled starter kit (MCP get_style).
func starterLibrary() (*pen.Document, error) {
	return pen.Parse(bytes.NewReader(starterKit), "")
}

// insertStarterKit merges the bundled starter library into the open
// document: its $kit.* variables and reusable origins are copied in
// (skipping ids that already exist), so instances can be placed
// immediately. Undoable.
func (s *session) insertStarterKit() {
	kit, err := pen.Parse(bytes.NewReader(starterKit), s.doc.Dir())
	if err != nil {
		s.status = "starter kit: " + err.Error()
		return
	}
	var added []string
	err = s.ws.Edit("Insert starter kit", func(d *pen.Document) error {
		if d.Variables == nil {
			d.Variables = map[string]*pen.Variable{}
		}
		for name, v := range kit.Variables {
			if _, ok := d.Variables[name]; !ok {
				d.Variables[name] = &pen.Variable{Type: v.Type, Value: pen.CloneValue(v.Value)}
			}
		}
		x := 0.0
		for _, c := range kit.Children {
			if d.FindLocal(c.ID) != nil {
				continue
			}
			cp := c.Clone()
			cp.Set("x", x)
			cp.Set("y", 0.0)
			x += 80
			d.AddChild(nil, cp)
			added = append(added, nodeLabel(cp))
		}
		return nil
	})
	if err != nil {
		s.status = err.Error()
		return
	}
	s.refresh()
	s.status = fmt.Sprintf("Starter kit: %d component(s) added", len(added))
}
