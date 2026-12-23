package editor

// font_picker.go is the inspector's font chooser: a searchable list of the
// installed families and the fonts imported into the document, with an
// action to import a font file into the document.

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"errors"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

type fontPickerState struct {
	open  bool
	query string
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
	query = strings.TrimSpace(query)
	var choices []fontChoice
	add := func(name string, document bool) {
		if matchesQuery(name, query) {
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

// fontPickerButton is the button showing the current font that opens the picker.
// It is made again when the font changes, which closes the picker.
func (a *editorApp) fontPickerButton(e *ble.Expanded, current func() string) {
	s := a.cv
	p := appPalette()
	st := &a.fontPicker
	open := bound(func() bool { return st.open }, func(v bool) { st.open = v })
	ui.DynamicOn(live(current), func(current string) {
		label := current
		if label == "" {
			label = "Default"
		}
		anchor := components.Button(label, components.ButtonSecondary).Style(style.Grow(1), style.MinWidth(0), style.TextAlign(style.Start)).Label("Choose font").Key("font-picker")
		anchor.OnClick(func() { open.Set(!open.Peek()) })
		components.Popover(anchor, open, func(panel ui.Element) {
			observeChanges(panel).Style(style.Width(260), style.Padding(8), style.Gap(6), style.Background(p.raised)).Children(func() {
				ui.TextInput(bound(func() string { return st.query }, func(v string) { st.query = v })).Placeholder("Search fonts…").Key("font-search").Label("Search fonts")
				ui.DynamicOn(live(func() string { return st.query }), func(query string) {
					choices := s.pickableFonts(query)
					if len(choices) == 0 {
						components.Text("No fonts match.").Style(style.FontSize(11), style.TextColor(p.muted))
						return
					}
					ui.List(choices, func(c fontChoice) string { return c.Name }, func(choice fontChoice, _ ui.ListRow) {
						fill := style.Attr{}
						if strings.EqualFold(choice.Name, current) {
							fill = style.Background(p.selected)
						}
						components.Button(choice.Name, components.ButtonGhost).Style(style.Width(style.Fill), style.TextAlign(style.Start), fill).Label(choice.Name).OnClick(func() {
							a.showError(s.editProps("Set Font", a.fresh(e), func() { s.setBindingValue(a.fresh(e), "fontFamily", choice.Name) }))
							st.open, st.query = false, ""
						})
					}).Label("Fonts").Style(style.Width(style.Fill), style.Height(240))
				})
				components.Button("Add font file…", components.ButtonGhost).Style(style.Width(style.Fill)).OnClick(func() {
					go func() {
						defer errorreport.RecoverAndRepanicWithTags("editorApp.fontPickerButton", "editor")
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Add font file", Filters: []mygo.FileFilter{{Name: "Fonts", Extensions: fonts.FileExtensions}}})
						if errors.Is(err, mygo.ErrCanceled) || err == nil && len(paths) == 0 {
							return
						}
						update(a.win, func() {
							if err == nil {
								_, err = s.AddFontFile(paths[0])
							}
							reportError(err)
						})
					}()
				})
			})
		})
	})
}
