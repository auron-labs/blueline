package session

// fonts.go loads the fonts a design uses: those kept with it and its
// libraries, and families the machine lacks, from the cache or Google Fonts.
// Fonts registered here change how text measures, so the layout is dropped.

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"fmt"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
)

// MissingFontUse records one font family the document asks for that is not
// installed, and the ids of the layers using it.
type MissingFontUse struct {
	Family  string
	NodeIDs []string
}

// Summary renders the use for display, e.g. "Inter · 3 layers".
func (u MissingFontUse) Summary() string {
	if len(u.NodeIDs) == 1 {
		return u.Family + " · 1 layer"
	}
	return fmt.Sprintf("%s · %d layers", u.Family, len(u.NodeIDs))
}

// missingFontsIn lists the missing families among a document's font uses,
// merging values that request the same family.
func missingFontsIn(uses []ble.FontUse) []MissingFontUse {
	var missing []MissingFontUse
	index := map[string]int{}
	for _, u := range uses {
		family, ok := fonts.Missing(u.Family)
		if !ok {
			continue
		}
		i, seen := index[strings.ToLower(family)]
		if !seen {
			i = len(missing)
			index[strings.ToLower(family)] = i
			missing = append(missing, MissingFontUse{Family: family})
		}
		missing[i].NodeIDs = append(missing[i].NodeIDs, u.NodeIDs...)
	}
	return missing
}

// fontFetchConcurrency bounds the families fetched together.
const fontFetchConcurrency = 4

// LoadMissingFonts registers the design's missing families from the cache and
// fetches the rest from Google Fonts, completing before it returns.
func (s *Session) LoadMissingFonts() {
	if fetch, arrived := s.MissingFontLoad(); fetch != nil {
		fetch()
		arrived()
	}
}

// MissingFontLoad registers the fonts kept with the design and its libraries
// and the cached faces of its missing families, and returns the steps that
// fetch and then lay out the rest, or nil if none remain. Failures to fetch or
// register a font are left in Status. fetch may run off the UI thread; arrived
// must run back on it.
func (s *Session) MissingFontLoad() (fetch, arrived func()) {
	s.LoadDocumentFonts()
	s.Layout()
	var faces map[string][]fonts.Face
	var fetches []func() error
	var families, failures []string
	var cached bool
	// Values such as "Geist" and "Geist, sans-serif" name one family, which
	// is fetched once.
	seen := map[string]bool{}
	for _, use := range s.fontUses {
		list := fonts.Families(use.Family)
		if len(list) == 0 {
			continue
		}
		family := fonts.ResolveFamily(list[0])
		_, missing := fonts.Missing(use.Family)
		if !missing && !fonts.Downloaded(family) {
			continue
		}
		if seen[strings.ToLower(family)] {
			continue
		}
		seen[strings.ToLower(family)] = true
		if missing {
			ok, err := fonts.RegisterCached(family)
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", family, err))
			}
			cached = cached || ok
		}
		if faces == nil {
			faces = s.fontFaces()
		}
		step, err := fonts.Fetch(family, faces[strings.ToLower(family)])
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", family, err))
			continue
		}
		if step != nil {
			fetches = append(fetches, step)
			families = append(families, family)
		}
	}
	if cached {
		s.InvalidateLayout()
		s.Redraw()
	}
	s.reportFontFailures(failures)
	if len(fetches) == 0 {
		return nil, nil
	}
	var fetchFailures []string
	fetch = func() {
		var mu sync.Mutex
		var g errgroup.Group
		g.SetLimit(fontFetchConcurrency)
		for _, step := range fetches {
			g.Go(func() error {
				if err := step(); err != nil {
					mu.Lock()
					fetchFailures = append(fetchFailures, err.Error())
					mu.Unlock()
				}
				return nil
			})
		}
		_ = g.Wait()
	}
	arrived = func() {
		var added bool
		for _, family := range families {
			ok, err := fonts.RegisterCached(family)
			if err != nil {
				fetchFailures = append(fetchFailures, fmt.Sprintf("%s: %v", family, err))
			}
			added = ok || added
		}
		if added {
			s.InvalidateLayout()
			s.Redraw()
		}
		s.reportFontFailures(fetchFailures)
	}
	return fetch, arrived
}

// reportFontFailures leaves the fonts that could not be loaded in the status
// line, so the missing-fonts note is not the only hint.
func (s *Session) reportFontFailures(failures []string) {
	if len(failures) > 0 {
		s.Status = "Could not load fonts: " + strings.Join(failures, "; ")
		s.Redraw()
	}
}

// fontFaces are the faces the laid out design asks of each family, by
// lowercased name.
func (s *Session) fontFaces() map[string][]fonts.Face {
	faces := map[string][]fonts.Face{}
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if n := e.Node; n.Type == "text" || n.Type == "note" {
			t := s.Doc.ThemeAt(e)
			value, _ := s.Doc.EvalStr(n, "fontFamily", t)
			if list := fonts.Families(value); len(list) > 0 {
				weight, italic := s.Doc.FontFace(n, t)
				key := strings.ToLower(fonts.ResolveFamily(list[0]))
				if f := (fonts.Face{Weight: weight, Italic: italic}); !slices.Contains(faces[key], f) {
					faces[key] = append(faces[key], f)
				}
			}
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, root := range s.Layout().Shown() {
		walk(root)
	}
	return faces
}
