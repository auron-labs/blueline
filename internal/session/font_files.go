package session

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/ui"
	"github.com/tdewolff/font"
	"golang.org/x/image/font/sfnt"
)

const fontsDir = "fonts"

// FontFileExtensions are the font files a design can import. The text engine
// loads TrueType and OpenType; WOFF and WOFF2 are unpacked to those first.
var FontFileExtensions = []string{"ttf", "otf", "woff", "woff2"}

// sfntFont returns the TrueType or OpenType data of a font file, unpacking
// WOFF and WOFF2 web fonts.
func sfntFont(data []byte) ([]byte, error) {
	unpack := func(parse func([]byte) ([]byte, error)) ([]byte, error) {
		out, err := parse(data)
		if err != nil {
			return nil, fmt.Errorf("unpack web font: %w", err)
		}
		return out, nil
	}
	switch {
	case bytes.HasPrefix(data, []byte("wOFF")):
		return unpack(font.ParseWOFF)
	case bytes.HasPrefix(data, []byte("wOF2")):
		return unpack(font.ParseWOFF2)
	}
	return data, nil
}

// LoadDocumentFonts registers the document's imported fonts with the text
// engine. The engine has no way to unregister, so a font stays loaded for
// the rest of the run.
func (s *Session) LoadDocumentFonts() {
	if s.Doc.Blueline == nil || s.Doc.Dir() == "" {
		return
	}
	for _, file := range s.Doc.Blueline.Fonts {
		// The list comes from the file; only load fonts kept with the document.
		if !filepath.IsLocal(filepath.FromSlash(file)) {
			s.Status = "Ignored font outside the document's folder: " + file
			continue
		}
		if _, err := s.registerFontFile(filepath.Join(s.Doc.Dir(), filepath.FromSlash(file)), file); err != nil {
			s.Status = err.Error()
		}
	}
}

// registerFont adds a font to the text engine under family and drops the
// installed-families snapshot, which no longer matches what it renders.
func registerFont(data []byte, family string) error {
	if err := ui.RegisterFont(data, family); err != nil {
		return fmt.Errorf("register font %s: %w", family, err)
	}
	installedMu.Lock()
	installedSet = nil
	installedMu.Unlock()
	render.ForgetShapedText()
	return nil
}

func (s *Session) registerFontFile(src, file string) (string, error) {
	data, err := os.ReadFile(src) //nolint:gosec // G304: src is the font file the user asked to add
	if err != nil {
		return "", fmt.Errorf("read %s: %w", src, err)
	}
	data, err = sfntFont(data)
	if err != nil {
		return "", fmt.Errorf("%s is not a usable font: %w", filepath.Base(src), err)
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
func (s *Session) AddFontFile(src string) (string, error) {
	if ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(src), ".")); !slices.Contains(FontFileExtensions, ext) {
		return "", fmt.Errorf("%s: fonts must be .ttf, .otf, .woff or .woff2 files", filepath.Base(src))
	}
	file := path.Join(fontsDir, filepath.Base(src))
	dst := filepath.Join(s.Doc.Dir(), filepath.FromSlash(file))
	if src != dst {
		data, err := os.ReadFile(src) //nolint:gosec // G304: src is the font file the user asked to add
		if err != nil {
			return "", fmt.Errorf("read %s: %w", src, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: document fonts are meant to be readable
			return "", fmt.Errorf("create fonts folder: %w", err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil { //nolint:gosec // G306: document fonts are meant to be readable
			return "", fmt.Errorf("write %s: %w", dst, err)
		}
	}
	family, err := s.registerFontFile(dst, file)
	if err != nil {
		if src != dst {
			_ = os.Remove(dst)
		}
		return "", err
	}
	err = s.WS.EditSimple("Add font", func(d *ble.Document) {
		if d.Blueline == nil {
			d.Blueline = &ble.BluelineMetadata{SchemaVersion: 1}
		}
		for _, existing := range d.Blueline.Fonts {
			if existing == file {
				return
			}
		}
		d.Blueline.Fonts = append(d.Blueline.Fonts, file)
	})
	return family, err
}

// DocumentFontFamilies returns the families of the fonts the document
// imported, in order.
func (s *Session) DocumentFontFamilies() []string {
	if s.Doc.Blueline == nil {
		return nil
	}
	var families []string
	for _, file := range s.Doc.Blueline.Fonts {
		if family := s.fontFamilies[file]; family != "" {
			families = append(families, family)
		}
	}
	return families
}
