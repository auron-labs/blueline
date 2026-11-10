package editor

import (
	"penpoc/internal/pen"
	"penpoc/internal/session"
)

// CombineSelection merges the selected shapes with a boolean operation as one
// undo step and selects the result.
func (s *canvas) CombineSelection(op string) {
	sel := s.SelectionNodes()
	ids := make([]string, len(sel))
	for i, e := range sel {
		ids[i] = e.Node.ID
	}
	s.runPathEdit(session.BooleanLabels[op], func(d *pen.Document) (*pen.Node, error) { return session.BooleanShapes(d, s.Measurer(), op, ids) })
}

func (s *canvas) OutlineSelection() {
	sel := s.SelectionNodes()
	if len(sel) != 1 {
		s.Status = "Select one shape to outline its stroke."
		return
	}
	id := sel[0].Node.ID
	s.runPathEdit("Outline stroke", func(d *pen.Document) (*pen.Node, error) { return session.OutlineStroke(d, s.Measurer(), id) })
}

func (s *canvas) runPathEdit(label string, edit func(d *pen.Document) (*pen.Node, error)) {
	var created *pen.Node
	err := s.WS.Edit(label, func(d *pen.Document) (err error) {
		created, err = edit(d)
		return err
	})
	if err != nil {
		s.Status = err.Error()
		return
	}
	_ = s.SelectByID([]string{created.ID})
}
