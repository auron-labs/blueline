package session

import "maquette/internal/mqt"

// SlotSuggestions returns the component ids a slot frame suggests and
// whether e is a slot at all, in an origin or inside an instance.
func SlotSuggestions(e *mqt.Expanded) ([]string, bool) {
	if ids, ok := e.Node.Slot(); ok {
		return ids, true
	}
	if e.Source != nil {
		return e.Source.Slot()
	}
	return nil, false
}
