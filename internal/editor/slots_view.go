package editor

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/pen"
	"penpoc/internal/session"
)

// slotSection is the inspector block for slots: Make slot on an eligible
// empty frame, suggested components on a slot in the origin, and the
// suggestions to insert on a slot in an instance.
func (a *editorApp) slotSection(c *ui.Context, e *pen.Expanded) {
	s := a.cv
	if s.canMakeSlot(e) {
		components.Button(c.Key("make-slot"), "Make slot", components.ButtonSecondary).OnClick(s.makeSlot)
		return
	}
	suggested, ok := session.SlotSuggestions(e)
	if !ok {
		return
	}
	choices := s.slotChoices()
	label := func(id string) string {
		if i := slices.IndexFunc(choices, func(ch slotChoice) bool { return ch.ID == id }); i >= 0 {
			return choices[i].Label
		}
		return id
	}
	if s.isOriginSlot(e) {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			components.Text(c, "Slot").Bold()
			components.Button(c.Key("slot-add"), "+", components.ButtonSecondary).Label("Choose suggested components").OnClick(func() {
				a.slotPicking = !a.slotPicking
			})
			components.Button(c.Key("slot-remove"), "Remove slot", components.ButtonSecondary).OnClick(func() {
				a.slotPicking = false
				s.removeSlot()
			})
		})
		for _, id := range suggested {
			id := id
			components.Button(c.Key("slot-suggested-"+id), "◇ "+label(id)+"  ×", components.ButtonSecondary).Label("Remove suggestion " + label(id)).OnClick(func() {
				s.toggleSlotSuggestion(e, id)
			})
		}
		if a.slotPicking {
			for _, ch := range choices {
				ch := ch
				if slices.Contains(suggested, ch.ID) {
					continue
				}
				components.Button(c.Key("slot-pick-"+ch.ID), "◇ "+ch.Label, components.ButtonSecondary).OnClick(func() {
					s.toggleSlotSuggestion(e, ch.ID)
				})
			}
		}
		return
	}
	if _, path, ok := s.slotTarget(e); ok {
		components.Text(c, "Slot · "+path).Bold()
		for _, id := range suggested {
			id := id
			components.Button(c.Key("slot-"+id), "◇ "+label(id), components.ButtonSecondary).OnClick(func() { s.insertIntoSlot(id) })
		}
	}
}
