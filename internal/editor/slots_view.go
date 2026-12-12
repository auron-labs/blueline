package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// slotSection is the inspector block for slots: Make slot on an eligible
// empty frame, suggested components on a slot in the origin, and the
// suggestions to insert on a slot in an instance.
func (a *editorApp) slotSection(e *ble.Expanded) {
	rebuilt(func() {
		e := a.fresh(e)
		if a.cv.hasSlotControls(e) {
			propertySection("Slot", func() { a.slotBlock(e) })
		}
	})
}

// hasSlotControls reports whether slotBlock has anything to offer for e.
func (s *canvas) hasSlotControls(e *ble.Expanded) bool {
	if s.canMakeSlot(e) {
		return true
	}
	if _, ok := session.SlotSuggestions(e); !ok {
		return false
	}
	_, _, inInstance := s.slotTarget(e)
	return inInstance || s.isOriginSlot(e)
}

func (a *editorApp) slotBlock(e *ble.Expanded) {
	s := a.cv
	if s.canMakeSlot(e) {
		components.Button("Make slot", components.ButtonSecondary).OnClick(s.makeSlot)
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
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			components.Button("+", components.ButtonSecondary).Label("Choose suggested components").OnClick(func() {
				a.slotPicking = !a.slotPicking
			})
			components.Button("Remove slot", components.ButtonSecondary).OnClick(func() {
				a.slotPicking = false
				s.removeSlot()
			})
		})
		for _, id := range suggested {
			components.Button("◇ "+label(id)+"  ×", components.ButtonSecondary).Label("Remove suggestion " + label(id)).OnClick(func() {
				s.toggleSlotSuggestion(e, id)
			})
		}
		if a.slotPicking {
			for _, ch := range choices {
				if slices.Contains(suggested, ch.ID) {
					continue
				}
				components.Button("◇ "+ch.Label, components.ButtonSecondary).OnClick(func() {
					s.toggleSlotSuggestion(e, ch.ID)
				})
			}
		}
		return
	}
	if _, path, ok := s.slotTarget(e); ok {
		components.Text(path).Style(style.FontSize(12), style.TextColor(appPalette().muted))
		for _, id := range suggested {
			components.Button("◇ "+label(id), components.ButtonSecondary).OnClick(func() { s.insertIntoSlot(id) })
		}
	}
}
