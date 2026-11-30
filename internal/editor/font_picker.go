package editor

// font_picker.go is the inspector's font chooser: a searchable list of the
// installed families and the fonts imported into the document, with an
// action to import a font file into the document.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type fontPickerState struct {
	open  bool
	query string
	list  ui.ListState
}

// fontChoice is a family in the picker; Document marks imported fonts.
type fontChoice struct {
	Name     string
	Document bool
}

// pickableFonts lists the document's fonts first, then the installed
// families, keeping those whose name contains query. Fonts registered for
// other documents are left out.
func (s *canvas) pickableFonts(query string) []fontChoice {
	query = strings.ToLower(strings.TrimSpace(query))
	var choices []fontChoice
	add := func(name string, document bool) {
		if strings.Contains(strings.ToLower(name), query) {
			choices = append(choices, fontChoice{name, document})
		}
	}
	own := map[string]bool{}
	for _, name := range s.DocumentFontFamilies() {
		own[name] = true
		add(name, true)
	}
	for _, f := range ui.FontFamilies() {
		if !f.Registered && !own[f.Name] {
			add(f.Name, false)
		}
	}
	return choices
}

func (a *editorApp) fontPickerButton(c *ui.Context, e *ble.Expanded, current string) {
	s := a.cv
	p := appPalette(c)
	st := &a.fontPicker
	label := current
	if label == "" {
		label = "Default"
	}
	anchor := components.Button(c.Key("font-picker"), label, components.ButtonSecondary).Grow(1).MinWidth(0).TextAlign(ui.Start).Label("Choose font")
	anchor.OnClick(func() { st.open = !st.open })
	components.Popover(c, anchor, &st.open, func(panel ui.Element) {
		panel.Width(260).Padding(8).Gap(6).Background(p.raised).Children(func() {
			ui.TextInput(c.Key("font-search"), &st.query).Placeholder("Search fonts…").Label("Search fonts")
			choices := s.pickableFonts(st.query)
			if len(choices) == 0 {
				components.Text(c, "No fonts match.").FontSize(11).TextColor(p.muted)
			} else {
				st.list.Key = func(row int) any { return choices[row].Name }
				ui.List(c, &st.list, len(choices), func(row int) {
					choice := choices[row]
					button := components.Button(c.Key("font-"+choice.Name), choice.Name, components.ButtonGhost).FillWidth().TextAlign(ui.Start).Label(choice.Name)
					if strings.EqualFold(choice.Name, current) {
						button.Background(p.selected)
					}
					button.OnClick(func() {
						a.showError(s.editProps("Set Font", e, func() { s.setBindingValue(e, "fontFamily", choice.Name) }))
						st.open, st.query = false, ""
					})
				}).Label("Fonts").FillWidth().Height(240)
			}
			components.Button(c, "Add font file…", components.ButtonGhost).FillWidth().OnClick(func() {
				go func() {
					defer errorreport.RecoverAndRepanicWithTags("editorApp.fontPickerButton", "editor")
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Add font file", Filters: []mygo.FileFilter{{Name: "Fonts", Extensions: session.FontFileExtensions}}})
					if err != nil || len(paths) == 0 {
						return
					}
					a.win.Update(func() {
						if _, err := s.AddFontFile(paths[0]); err != nil {
							reportError(err)
						}
					})
				}()
			})
		})
	})
}
