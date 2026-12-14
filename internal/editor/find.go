package editor

// find.go: finding text on the canvas. It searches what the design's visible
// text layers read, screen by screen.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"slices"
	"unicode"
)

type findOptions struct{ matchCase, wholeWord bool }

// matchRanges returns the [start, end) runes of each place query is in text,
// left to right and without overlaps.
func matchRanges(text, query string, opts findOptions) [][2]int {
	hay, needle := []rune(text), []rune(query)
	if len(needle) == 0 {
		return nil
	}
	if !opts.matchCase {
		for _, runes := range [][]rune{hay, needle} {
			for i, r := range runes {
				runes[i] = unicode.ToLower(r)
			}
		}
	}
	// A word ends between two runes unless both are part of one.
	boundary := func(i int) bool {
		return i == 0 || i == len(hay) || !wordRune(hay[i-1]) || !wordRune(hay[i])
	}
	var out [][2]int
	for i := 0; i+len(needle) <= len(hay); i++ {
		end := i + len(needle)
		if !slices.Equal(hay[i:end], needle) || opts.wholeWord && (!boundary(i) || !boundary(end)) {
			continue
		}
		out = append(out, [2]int{i, end})
		i = end - 1
	}
	return out
}

func wordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// findState is a design's find bar and what it found.
type findState struct {
	open    bool
	listed  bool // the matches are listed under the bar
	query   string
	opts    findOptions
	current int // the match shown, an index into matches
	// focus counts the requests for the bar's field to take the focus and
	// select the query.
	focus int

	// layers are each screen's text layers, kept while its Expanded is, so
	// that an edit reads only the screens it changed.
	layers   map[*ble.Expanded][]findLayer
	searched findSearch // what matches were found for
	matches  []findMatch
	rows     []findRow // matches as listed, nil until asked for
}

// findSearch is what a search depends on.
type findSearch struct {
	gen   uint64 // the layout generation
	query string
	opts  findOptions
}

// findLayer is a visible text layer and what it reads.
type findLayer struct {
	e       *ble.Expanded
	content string
	// ranges are the query's places in content, and rects where each is drawn
	// in the layer's layout frame, nil until measured; see matchRects. They
	// hold while e does, so that an edit does not measure every match again.
	ranges [][2]int
	rects  [][]ble.Rect
}

// findMatch is one place the query is in a text layer.
type findMatch struct {
	screen     *ble.Expanded // the screen, or loose layer, holding layer
	layer      *ble.Expanded
	content    string
	start, end int // runes of content
	text       *findLayer
	nth        int // the index of this match among the layer's
}

// is reports whether m and o are the same place in the same layer, as the
// layouts before and after an edit have it.
func (m findMatch) is(o findMatch) bool {
	return m.start == o.start && m.layer.Path() == o.layer.Path()
}

// findMatches are the matches of the query in the design as it now stands, in
// the order Enter steps through them; none while find is closed. They are
// searched for again only when the design or the search changes, keeping the
// match shown.
func (cv *canvas) findMatches() []findMatch {
	f := &cv.find
	if !f.open {
		return nil
	}
	laid := cv.layout()
	want := findSearch{cv.LayoutGen(), f.query, f.opts}
	if f.searched == want {
		return f.matches
	}
	was := f.matches
	f.searched, f.matches, f.rows = want, cv.searchText(laid), nil
	if f.current < len(was) {
		if i := slices.IndexFunc(f.matches, was[f.current].is); i >= 0 {
			f.current = i
		}
	}
	f.current = max(0, min(f.current, len(f.matches)-1))
	return f.matches
}

// searchText searches the screens in reading order, and each screen's layers
// in the order it holds them.
func (cv *canvas) searchText(laid *ble.LaidOut) []findMatch {
	f := &cv.find
	screens := screensIn(laid.Roots)
	slices.SortStableFunc(screens, func(a, b *ble.Expanded) int { return session.ReadingOrder(laid.Boxes[a], laid.Boxes[b]) })
	layers := make(map[*ble.Expanded][]findLayer, len(screens))
	var matches []findMatch
	for _, screen := range screens {
		texts, ok := f.layers[screen]
		if !ok {
			texts = cv.visibleText(screen)
		}
		layers[screen] = texts
		for i := range texts {
			t := &texts[i]
			if ranges := matchRanges(t.content, f.query, f.opts); !slices.Equal(ranges, t.ranges) {
				t.ranges, t.rects = ranges, nil
			}
			for n, r := range t.ranges {
				matches = append(matches, findMatch{screen: screen, layer: t.e, content: t.content, start: r[0], end: r[1], text: t, nth: n})
			}
		}
	}
	f.layers = layers
	return matches
}

// visibleText lists the text layers that show in e, e included.
func (cv *canvas) visibleText(e *ble.Expanded) []findLayer {
	shows := func(e *ble.Expanded) bool {
		enabled, ok := cv.Doc.EvalBool(e.Node, "enabled", cv.Doc.ThemeAt(e))
		return !ok || enabled
	}
	for parent := e.Parent; parent != nil; parent = parent.Parent {
		if !shows(parent) {
			return nil
		}
	}
	var out []findLayer
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if !shows(e) {
			return
		}
		if e.Node.Type == "text" {
			content, _ := cv.Doc.EvalStr(e.Node, "content", cv.Doc.ThemeAt(e))
			out = append(out, findLayer{e: e, content: content})
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	walk(e)
	return out
}

// openFind opens find with the field focused and the query selected, leaving
// the zoom and the selection alone. Text selected in the layer being edited
// becomes the query.
func (cv *canvas) openFind() {
	edited, selected := cv.textEdit.path, cv.textEdit.selected()
	if cv.textEdit.active() {
		cv.commitTextEdit()
	}
	f := &cv.find
	f.focus++
	if f.open && selected == "" {
		return
	}
	f.open = true
	if selected != "" {
		f.query = selected
	}
	matches := cv.findMatches()
	f.current = cv.firstMatchInView(matches)
	if selected != "" {
		if i := slices.IndexFunc(matches, func(m findMatch) bool { return m.layer.Path() == edited }); i >= 0 {
			f.current = i
		}
	}
}

// searchFor changes the query or its options and shows a match, one already
// in view if there is one.
func (cv *canvas) searchFor(query string, opts findOptions) {
	cv.find.query, cv.find.opts = query, opts
	cv.showMatch(cv.firstMatchInView(cv.findMatches()))
}

// stepMatch shows the match by places on, going round the ends.
func (cv *canvas) stepMatch(by int) {
	if n := len(cv.findMatches()); n > 0 {
		cv.showMatch((cv.find.current + by + n) % n)
	}
}

// matchedLayers are the paths of the layers that have a match, once each.
func (cv *canvas) matchedLayers() []string {
	var paths []string
	for _, m := range cv.findMatches() {
		// A layer's matches follow one another.
		if path := m.layer.Path(); len(paths) == 0 || paths[len(paths)-1] != path {
			paths = append(paths, path)
		}
	}
	return paths
}

// selectMatches selects every layer that has a match.
func (cv *canvas) selectMatches() {
	if paths := cv.matchedLayers(); len(paths) > 0 {
		cv.Sel, cv.Enter, cv.reveal = paths, "", paths[0]
	}
}

// closeFind closes find and selects the layer of the match shown. The query
// is kept for the next time.
func (cv *canvas) closeFind() {
	f := &cv.find
	if matches := cv.findMatches(); len(matches) > 0 {
		path := matches[f.current].layer.Path()
		cv.Sel, cv.Enter, cv.reveal = []string{path}, "", path
	}
	*f = findState{query: f.query, opts: f.opts, focus: f.focus}
}
