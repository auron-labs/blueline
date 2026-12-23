package editor

import (
	"blueline/internal/ble"
	"maps"
	"slices"
)

// slotChoice is a component a slot can suggest: one in this file or in an
// attached library, where the id is qualified with the library alias.
type slotChoice struct {
	ID    string
	Label string
}

// canMakeSlot reports whether e is an empty frame inside a component origin
// that is not a slot yet.
func (s *canvas) canMakeSlot(e *ble.Expanded) bool {
	if e.Node.Type != "frame" || len(e.Children) > 0 {
		return false
	}
	if ref, _ := e.InstanceOwner(); ref != nil {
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
func (s *canvas) isOriginSlot(e *ble.Expanded) bool {
	if ref, _ := e.InstanceOwner(); ref != nil {
		return false
	}
	_, ok := e.Node.Slot()
	return ok
}

func (s *canvas) makeSlot() {
	var frames []*ble.Expanded
	for _, e := range s.SelectionNodes() {
		if s.canMakeSlot(e) {
			frames = append(frames, e)
		}
	}
	if len(frames) == 0 {
		return
	}
	s.showError(s.WS.EditSimple("Make slot", func(*ble.Document) {
		for _, e := range frames {
			e.Node.Set("slot", []any{})
		}
	}))
}

func (s *canvas) removeSlot() {
	var frames []*ble.Expanded
	for _, e := range s.SelectionNodes() {
		if s.isOriginSlot(e) {
			frames = append(frames, e)
		}
	}
	if len(frames) == 0 {
		return
	}
	s.showError(s.WS.EditSimple("Remove slot", func(*ble.Document) {
		for _, e := range frames {
			e.Node.Set("slot", nil)
		}
	}))
}

// toggleSlotSuggestion adds id to the selected origin slot's suggestions, or
// removes it when already suggested.
func (s *canvas) toggleSlotSuggestion(e *ble.Expanded, id string) {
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
	s.showError(s.WS.EditSimple(label, func(*ble.Document) { e.Node.Set("slot", next) }))
}

// slotChoices lists the components a slot can suggest: this file's, then each
// attached library's under its alias.
func (s *canvas) slotChoices() []slotChoice {
	var out []slotChoice
	for _, c := range s.Doc.Components() {
		out = append(out, slotChoice{c.ID, c.Name()})
	}
	for _, alias := range slices.Sorted(maps.Keys(s.Doc.Imports)) {
		lib := s.Doc.Library(alias)
		if lib == nil {
			continue
		}
		for _, c := range lib.Components() {
			out = append(out, slotChoice{alias + ":" + c.ID, c.Name()})
		}
	}
	return out
}
