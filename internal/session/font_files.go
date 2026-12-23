package session

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const fontsDir = "fonts"

// LoadDocumentFonts registers the fonts imported into the document and into
// the libraries it uses with the text engine. The engine has no way to
// unregister, so a font stays loaded for the rest of the run.
func (s *Session) LoadDocumentFonts() {
	if s.loadFontsOf(s.Doc) {
		s.InvalidateLayout()
		s.Redraw()
	}
}

// loadFontsOf registers the font files of d and its libraries that this session
// has not tried yet, and reports whether any were added.
func (s *Session) loadFontsOf(d *ble.Document) (added bool) {
	if d.Blueline != nil && d.Dir() != "" {
		for _, file := range d.Blueline.Fonts {
			src := filepath.Join(d.Dir(), filepath.FromSlash(file))
			if _, tried := s.fontFiles[src]; tried {
				continue
			}
			// The list comes from the file; only load fonts kept with the document.
			if !filepath.IsLocal(filepath.FromSlash(file)) {
				s.fontFiles[src] = ""
				s.Status = "Ignored font outside the document's folder: " + file
				continue
			}
			if _, err := s.registerFontFile(src); err != nil {
				s.fontFiles[src] = ""
				s.Status = err.Error()
				continue
			}
			added = true
		}
	}
	for alias := range d.Imports {
		if lib := d.Library(alias); lib != nil {
			added = s.loadFontsOf(lib) || added
		}
	}
	return added
}

func (s *Session) registerFontFile(src string) (string, error) {
	data, err := os.ReadFile(src) //nolint:gosec // G304: src is a font the user chose or one kept in the document's folder
	if err != nil {
		return "", fmt.Errorf("read %s: %w", src, err)
	}
	family, err := fonts.AddFile(data)
	if err != nil {
		return "", fmt.Errorf("%s is not a usable font: %w", filepath.Base(src), err)
	}
	s.fontFiles[src] = family
	return family, nil
}

// AddFontFile copies a font into the document's fonts folder, records it in
// the document and makes it available to text. It returns the family.
func (s *Session) AddFontFile(src string) (string, error) {
	if ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(src), ".")); !slices.Contains(fonts.FileExtensions, ext) {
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
		if err := atomicfile.WriteFile(dst, data, 0o644); err != nil {
			return "", fmt.Errorf("write %s: %w", dst, err)
		}
	}
	family, err := s.registerFontFile(dst)
	if err != nil {
		if src != dst {
			_ = os.Remove(dst)
		}
		return "", err
	}
	err = s.WS.EditSimple("Add font", func(d *ble.Document) {
		d.EnsureBlueline()
		if slices.Contains(d.Blueline.Fonts, file) {
			return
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
		if family := s.fontFiles[filepath.Join(s.Doc.Dir(), filepath.FromSlash(file))]; family != "" {
			families = append(families, family)
		}
	}
	return families
}
