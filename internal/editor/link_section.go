package editor

// link_section.go: the Properties panel's choice of where presenting goes when
// a layer is clicked.

import (
	"blueline/internal/ble"
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// linkChoice is somewhere a layer can link to and how the panel names it.
type linkChoice struct {
	name string
	link ble.Link
}

// linkChoices are no link, the previous screen and every frame Present shows,
// then e's own link when it leads to none of them. A frame whose name is taken
// shows its id too.
func (cv *canvas) linkChoices(e *ble.Expanded) []linkChoice {
	choices := []linkChoice{{name: "None"}, {name: "Previous screen", link: ble.Link{Back: true}}}
	taken := map[string]bool{"None": true, "Previous screen": true}
	add := func(name, id string) {
		if taken[name] {
			name += " (" + id + ")"
		}
		taken[name] = true
		choices = append(choices, linkChoice{name, ble.Link{To: id}})
	}
	for _, slide := range cv.Slides() {
		add(slide.Name(), slide.Node.ID)
	}
	if link, ok := e.Node.Link(); ok && !slices.ContainsFunc(choices, func(c linkChoice) bool { return c.link == link }) {
		add("Missing frame", link.To)
	}
	return choices
}

// setLink links the layer e, or unlinks it with the zero Link.
func (cv *canvas) setLink(e *ble.Expanded, link ble.Link) error {
	return cv.editProps("Set link", e, func() {
		data := e.Node.WithLink(link)
		if ref, _ := e.InstanceOwner(); ref == nil && len(data) == 0 {
			e.Node.Set("blueline", nil)
			return
		}
		cv.setProp(e, "blueline", data)
	})
}

// linkSection chooses the frame that clicking the layer goes to in Present.
func (a *editorApp) linkSection(e *ble.Expanded) {
	s := a.cv
	unlinked := func() bool {
		_, linked := a.fresh(e).Node.Link()
		return !linked
	}
	names := func() []string {
		choices := s.linkChoices(a.fresh(e))
		out := make([]string, len(choices))
		for i, c := range choices {
			out[i] = c.name
		}
		return out
	}
	chosen := bound(func() string {
		e := a.fresh(e)
		link, _ := e.Node.Link()
		choices := s.linkChoices(e)
		return choices[slices.IndexFunc(choices, func(c linkChoice) bool { return c.link == link })].name
	}, func(name string) {
		e := a.fresh(e)
		for _, c := range s.linkChoices(e) {
			if c.name == name {
				a.showError(s.setLink(e, c.link))
				return
			}
		}
	})
	add := func() {
		ui.Show(live(unlinked), func() {
			components.IconButton(lucide.Plus(), "Add link", components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).PopoverMenuButton(func(m *ui.Menu) {
				for _, c := range s.linkChoices(a.fresh(e)) {
					if c.link == (ble.Link{}) {
						continue
					}
					m.Item(c.name).OnClick(act(func() {
						collapsedSections["Link"] = false
						a.showError(s.setLink(a.fresh(e), c.link))
					}))
				}
			})
		})
	}
	sectionWith("Link", sectionOptions{empty: unlinked, action: add}, func() {
		ui.Select(chosen, live(names)).Key("link-to").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(cellHeight), style.Background(appPalette().raised), style.BorderWidth(1), style.BorderColor(appPalette().raised)).Label("Link to")
	})
}
