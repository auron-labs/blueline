package editor

// starter.go merges the bundled starter kit (tools.StarterLibrary) into a
// document on demand.

import (
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/tools"
)

// insertStarterKit merges the bundled starter library into the open
// document: its $kit.* variables and reusable origins are copied in
// (skipping ids that already exist), so instances can be placed
// immediately. Undoable.
func (s *canvas) insertStarterKit() {
	kit, err := tools.StarterLibrary(s.Doc.Dir())
	if err != nil {
		s.Status = "starter kit: " + err.Error()
		return
	}
	var added []string
	err = s.WS.Edit("Insert starter kit", func(d *mqt.Document) error {
		if d.Variables == nil {
			d.Variables = map[string]*mqt.Variable{}
		}
		for name, v := range kit.Variables {
			if _, ok := d.Variables[name]; !ok {
				d.Variables[name] = &mqt.Variable{Type: v.Type, Value: mqt.CloneValue(v.Value)}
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
			added = append(added, cp.Label())
		}
		return nil
	})
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.Status = fmt.Sprintf("Starter kit: %d component(s) added", len(added))
}
