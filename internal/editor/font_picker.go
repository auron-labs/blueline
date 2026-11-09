package editor

// font_picker.go is the inspector's font chooser: a searchable list of the
// installed families and the fonts imported into the document, with an
// action to import a font file into the document.

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"golang.org/x/image/font/sfnt"

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

// fontsDir holds imported font files, beside the document.
const fontsDir = "fonts"

// The text engine loads TrueType and OpenType fonts only.
var fontFileExtensions = []string{"ttf", "otf"}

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
func (s *session) pickableFonts(query string) []fontChoice {
	query = strings.ToLower(strings.TrimSpace(query))
	var choices []fontChoice
	add := func(name string, document bool) {
		if strings.Contains(strings.ToLower(name), query) {
			choices = append(choices, fontChoice{name, document})
		}
	}
	own := map[string]bool{}
	for _, name := range s.documentFontFamilies() {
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

// documentFontFamilies names the families of the document's imported fonts.
func (s *session) documentFontFamilies() []string {
	if s.doc.Penpoc == nil {
		return nil
	}
	var families []string
	for _, file := range s.doc.Penpoc.Fonts {
		if family := s.fontFamilies[file]; family != "" {
			families = append(families, family)
		}
	}
	return families
}

// loadDocumentFonts registers the document's imported fonts with the text
// engine. The engine has no way to unregister, so a font stays loaded for
// the rest of the run.
func (s *session) loadDocumentFonts() {
	if s.doc.Penpoc == nil || s.doc.Dir() == "" {
		return
	}
	for _, file := range s.doc.Penpoc.Fonts {
		// The list comes from the file; only load fonts kept with the document.
		if !filepath.IsLocal(filepath.FromSlash(file)) {
			s.status = "Ignored font outside the document's folder: " + file
			continue
		}
		if _, err := s.registerFontFile(filepath.Join(s.doc.Dir(), filepath.FromSlash(file)), file); err != nil {
			s.status = err.Error()
		}
	}
}

// registerFont adds a font to the text engine under family and drops the
// installed-families snapshot, which no longer matches what it renders.
func registerFont(data []byte, family string) error {
	if err := ui.RegisterFont(data, family); err != nil {
		return err
	}
	installedMu.Lock()
	installedSet = nil
	installedMu.Unlock()
	return nil
}

// registerFontFile loads a font file for text and remembers its family
// under the document path file.
func (s *session) registerFontFile(src, file string) (string, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	parsed, err := sfnt.Parse(data)
	if err != nil {
		return "", fmt.Errorf("%s is not a usable font: %w", filepath.Base(src), err)
	}
	family, err := parsed.Name(&sfnt.Buffer{}, sfnt.NameIDFamily)
	if err != nil || family == "" {
		return "", fmt.Errorf("%s has no family name", filepath.Base(src))
	}
	if err := registerFont(data, family); err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(src), err)
	}
	if s.fontFamilies == nil {
		s.fontFamilies = map[string]string{}
	}
	s.fontFamilies[file] = family
	return family, nil
}

// AddFontFile copies a font into the document's fonts folder, records it in
// the document and makes it available to text. It returns the family.
func (s *session) AddFontFile(src string) (string, error) {
	if ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(src), ".")); ext != "ttf" && ext != "otf" {
		return "", fmt.Errorf("%s: fonts must be .ttf or .otf files", filepath.Base(src))
	}
	file := path.Join(fontsDir, filepath.Base(src))
	dst := filepath.Join(s.doc.Dir(), filepath.FromSlash(file))
	if src != dst {
		data, err := os.ReadFile(src)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return "", err
		}
	}
	family, err := s.registerFontFile(dst, file)
	if err != nil {
		if src != dst {
			os.Remove(dst)
		}
		return "", err
	}
	err = s.ws.EditSimple("Add font", func(d *pen.Document) {
		if d.Penpoc == nil {
			d.Penpoc = &pen.PenpocMetadata{SchemaVersion: 1}
		}
		for _, existing := range d.Penpoc.Fonts {
			if existing == file {
				return
			}
		}
		d.Penpoc.Fonts = append(d.Penpoc.Fonts, file)
	})
	if err == nil {
		s.refresh()
	}
	return family, err
}

// fontPickerButton shows the current family and opens the picker.
func (a *editorApp) fontPickerButton(c *ui.Context, e *pen.Expanded, current string) {
	s := a.sess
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
						a.bindingResult(s.ws.EditSimple("Set Font", func(d *pen.Document) { s.setBindingValue(e, "fontFamily", choice.Name) }))
						st.open, st.query = false, ""
					})
				}).Label("Fonts").FillWidth().Height(240)
			}
			components.Button(c, "Add font file…", components.ButtonGhost).FillWidth().OnClick(func() {
				go func() {
					defer errreport.Recover()
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Add font file", Filters: []mygo.FileFilter{{Name: "Fonts", Extensions: fontFileExtensions}}})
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
