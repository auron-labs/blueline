package editor

import (
	"maps"
	"slices"

	"penpoc/internal/pen"
)

// slotChoice is a component a slot can suggest: one in this file or in an
// attached library, where the id is qualified with the library alias.
type slotChoice struct {
	ID    string
	Label string
}

// slotSuggestions returns the component ids a slot frame suggests and
// whether e is a slot at all, in an origin or inside an instance.
func slotSuggestions(e *pen.Expanded) ([]string, bool) {
	if ids, ok := e.Node.Slot(); ok {
		return ids, true
	}
	if e.Source != nil {
		return e.Source.Slot()
	}
	return nil, false
}

// canMakeSlot reports whether e is an empty frame inside a component origin
// that is not a slot yet.
func (s *session) canMakeSlot(e *pen.Expanded) bool {
	if e.Node.Type != "frame" || len(e.Children) > 0 {
		return false
	}
	if ref, _ := s.refOwner(e); ref != nil {
		return false
	}
	if _, ok := e.Node.Slot(); ok {
		return false
	}
	for p := e.Parent; p != nil; p = p.Parent {
		if p.Node.Reusable() {
			return true
		}
	}
	return false
}

// isOriginSlot reports whether e is a slot frame in a document's own
// component origin, whose suggestions can be edited.
func (s *session) isOriginSlot(e *pen.Expanded) bool {
	if ref, _ := s.refOwner(e); ref != nil {
		return false
	}
	_, ok := e.Node.Slot()
	return ok
}

// makeSlot turns the selected eligible frames into slots.
func (s *session) makeSlot() {
	var frames []*pen.Expanded
	for _, e := range s.selectionNodes() {
		if s.canMakeSlot(e) {
			frames = append(frames, e)
		}
	}
	if len(frames) == 0 {
		return
	}
	s.ws.EditSimple("Make slot", func(*pen.Document) {
		for _, e := range frames {
			e.Node.Set("slot", []any{})
		}
	})
	s.refresh()
}

// removeSlot clears slot status, and its suggestions, from the selected slots.
func (s *session) removeSlot() {
	var frames []*pen.Expanded
	for _, e := range s.selectionNodes() {
		if s.isOriginSlot(e) {
			frames = append(frames, e)
		}
	}
	if len(frames) == 0 {
		return
	}
	s.ws.EditSimple("Remove slot", func(*pen.Document) {
		for _, e := range frames {
			e.Node.Set("slot", nil)
		}
	})
	s.refresh()
}

// toggleSlotSuggestion adds id to the selected origin slot's suggestions, or
// removes it when already suggested.
func (s *session) toggleSlotSuggestion(e *pen.Expanded, id string) {
	if !s.isOriginSlot(e) {
		return
	}
	current, _ := e.Node.Slot()
	next := []any{}
	for _, existing := range current {
		if existing != id {
			next = append(next, existing)
		}
	}
	if len(next) == len(current) {
		next = append(next, id)
	}
	label := "Suggest slot component"
	if len(next) < len(current) {
		label = "Remove slot suggestion"
	}
	s.ws.EditSimple(label, func(*pen.Document) { e.Node.Set("slot", next) })
	s.refresh()
}

// slotChoices lists the components a slot can suggest: this file's, then each
// attached library's under its alias.
func (s *session) slotChoices() []slotChoice {
	var out []slotChoice
	for _, c := range s.doc.Components() {
		out = append(out, slotChoice{c.ID, c.Label()})
	}
	for _, alias := range slices.Sorted(maps.Keys(s.doc.Imports)) {
		lib := s.doc.Library(alias)
		if lib == nil {
			continue
		}
		for _, c := range lib.Components() {
			out = append(out, slotChoice{alias + ":" + c.ID, c.Label()})
		}
	}
	return out
}
