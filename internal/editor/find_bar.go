package editor

// find_bar.go: the find bar at the canvas's top right and the list of
// matches under it.

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const (
	findWidth         = 400
	findInset         = 16 // from the canvas's top and right
	findBarHeight     = 40
	findHeadingHeight = 28
	findRowHeight     = 32
	findRowGap        = 2
	findListPadding   = 8
	findFooterHeight  = 40
	// findLead is how much of a line a row keeps before its match.
	findLead = 24
)

// findRow is a line of the match list: a screen's heading, or a match.
type findRow struct {
	key   string
	match int // index into the matches, -1 for a heading
	// heading
	screen string
	count  int
	// match: its line around it, and the layer it is in
	before, found, after, layer string
}

// findRows lists matches under a heading for each screen.
func findRows(matches []findMatch) []findRow {
	var rows []findRow
	heading := 0
	for i, m := range matches {
		if i == 0 || m.screen != matches[i-1].screen {
			heading = len(rows)
			rows = append(rows, findRow{match: -1, screen: m.screen.Node.Label()})
		}
		rows[heading].count++
		before, found, after := matchLine(m.content, m.start, m.end)
		r := findRow{match: i, before: before, found: found, after: after, layer: m.layer.Node.Label()}
		r.key = strings.Join([]string{strconv.Itoa(i), m.layer.Path(), before, found, after, r.layer}, "\x00")
		rows = append(rows, r)
	}
	for i := range rows {
		if rows[i].match < 0 {
			rows[i].key = strings.Join([]string{"screen", strconv.Itoa(i), rows[i].screen, strconv.Itoa(rows[i].count)}, "\x00")
		}
	}
	return rows
}

// matchLine is the line of content holding the runes [start, end), cut around
// them and shortened before them so that they show.
func matchLine(content string, start, end int) (before, found, after string) {
	runes := []rune(content)
	before, found, after = string(runes[:start]), string(runes[start:end]), string(runes[end:])
	if i := strings.LastIndexByte(before, '\n'); i >= 0 {
		before = before[i+1:]
	}
	after, _, _ = strings.Cut(after, "\n")
	if lead := []rune(before); len(lead) > findLead {
		before = "…" + string(lead[len(lead)-findLead:])
	}
	return before, found, after
}

// findRows is the list of the matches as they now stand.
func (cv *canvas) findRows() []findRow {
	matches := cv.findMatches()
	if cv.find.rows == nil {
		cv.find.rows = findRows(matches)
	}
	return cv.find.rows
}

// findListHeight is the height of the list showing all of rows.
func findListHeight(rows []findRow) float32 {
	height := float32(1 + findListPadding + findRowGap*max(0, len(rows)-1))
	for _, r := range rows {
		if r.match < 0 {
			height += findHeadingHeight
			continue
		}
		height += findRowHeight
	}
	return height
}

// showsCanvas reports whether the design's canvas is in view: not the design
// system catalogue, the browser or a presentation.
func (a *editorApp) showsCanvas() bool {
	return !a.showsCatalogue() && !a.browser.open && !a.cv.present.active()
}

// openFind finds in what the editor shows: it takes the focus to the design
// system catalogue's search, or opens find on the canvas.
func (a *editorApp) openFind() {
	switch {
	case a.showsCatalogue():
		a.catalogue.focusSearch = true
	case a.showsCanvas():
		a.cv.openFind()
	}
}

// findShortcut runs find for its key, pressed anywhere in the view it is in.
func (a *editorApp) findShortcut() {
	ui.DynamicOn(live(func() shortcut { return commandByID("find").shortcuts()[0] }), func(key shortcut) {
		ui.Shortcut(key.mods, key.key, act(a.openFind))
	})
}

// designName names the design in the find field.
func (a *editorApp) designName() string {
	if a.doc != nil {
		name := filepath.Base(a.doc.State().Name)
		if name = strings.TrimSuffix(strings.TrimSuffix(name, ".ble"), ".lib"); name != "." {
			return name
		}
	}
	return "design"
}

// findBar floats at the canvas's top right while find is open.
func (a *editorApp) findBar() {
	p := appPalette()
	closeFind := func() {
		a.cv.closeFind()
		a.canvasEl.Focus()
		changed()
	}
	width := func() float32 {
		if a.canvasWidth <= 0 {
			return findWidth
		}
		return max(0, min(findWidth, a.canvasWidth-2*findInset))
	}
	panel := ui.Column().Style(style.Position(style.Absolute), style.Top(findInset), style.Right(findInset),
		style.Width(live(width)), style.MaxHeight(live(func() float32 { return max(findBarHeight, float32(a.cv.viewH)-2*findInset) })),
		style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.strong), style.Radius(8), style.Overflow(style.Clip),
		style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Color: style.RGBA(0, 0, 0, .35)}))
	panel.Label("Find").KeepFocus()
	panel.OnShortcut(0, ui.KeyEscape, closeFind)
	panel.OnShortcut(ui.Alt, ui.KeyEnter, act(func() { a.cv.selectMatches() }))
	panel.Children(func() {
		a.findQueryRow(closeFind)
		listed := func() bool { return a.cv.find.listed && len(a.cv.findMatches()) > 0 }
		ui.Show(live(listed), a.findList)
	})
}

// findQueryRow is the field, the count of matches and the bar's buttons.
func (a *editorApp) findQueryRow(closeFind func()) {
	p := appPalette()
	none := func() bool { return len(a.cv.findMatches()) == 0 }
	missed := func() bool { return a.cv.find.query != "" && none() }
	button := func(icon *ui.SVG, label string, click func()) ui.Element {
		return components.IconButton(icon, label, components.IconButtonPlain).Tooltip(label).
			Style(style.Width(24), style.Height(24), style.Radius(4), style.TextColor(p.muted)).OnClick(act(click))
	}
	toggle := func(icon *ui.SVG, label string, on func() bool, click func()) ui.Element {
		return button(icon, label, click).Selected(live(on)).Style(style.Checked(style.Background(p.subtle), style.TextColor(p.accent)))
	}
	group := func(children func()) {
		ui.Row().Style(style.Gap(2), style.NoShrink(true), style.Align(style.Center)).Children(children)
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(findBarHeight), style.NoShrink(true), style.Padding(0, 8, 0, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
		navIcon(lucide.Search(), 16)
		query := bound(func() string { return a.cv.find.query }, func(v string) { a.cv.searchFor(v, a.cv.find.opts) })
		field := ui.TextInputBase(query).Placeholder("Find in " + a.designName())
		field.Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).Label("Find text").FocusRing(false).AutoFocus()
		field.OnSubmit(act(func() { a.cv.stepMatch(1) }))
		field.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEnter || k.Mods != ui.Shift {
				return false
			}
			a.cv.stepMatch(-1)
			changed()
			return true
		})
		ui.Watch(live(func() int { return a.cv.find.focus }), func(_, _ int) {
			// A query just prefilled has to be in the field to be selected.
			field.ReplaceText(0, math.MaxInt, a.cv.find.query)
			field.Focus()
			field.SetTextSelection(0, math.MaxInt)
		})
		ui.Text(live(func() string {
			switch n := len(a.cv.findMatches()); {
			case a.cv.find.query == "":
				return ""
			case n == 0:
				return "No results"
			default:
				return fmt.Sprintf("%d of %d", a.cv.find.current+1, n)
			}
		})).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true), style.NoShrink(true),
			style.When(live(missed), style.TextColor(p.danger)))
		group(func() {
			toggle(lucide.CaseSensitive(), "Match case", func() bool { return a.cv.find.opts.matchCase }, func() {
				opts := a.cv.find.opts
				opts.matchCase = !opts.matchCase
				a.cv.searchFor(a.cv.find.query, opts)
			})
			toggle(lucide.WholeWord(), "Whole word", func() bool { return a.cv.find.opts.wholeWord }, func() {
				opts := a.cv.find.opts
				opts.wholeWord = !opts.wholeWord
				a.cv.searchFor(a.cv.find.query, opts)
			})
		})
		ui.Box().Style(style.Width(1), style.Height(16), style.NoShrink(true), style.Background(p.strong))
		group(func() {
			button(lucide.ChevronUp(), "Previous match", func() { a.cv.stepMatch(-1) }).Disabled(live(none))
			button(lucide.ChevronDown(), "Next match", func() { a.cv.stepMatch(1) }).Disabled(live(none))
			toggle(lucide.List(), "List matches", func() bool { return a.cv.find.listed && !none() }, func() {
				a.cv.find.listed = !a.cv.find.listed
			}).Disabled(live(none))
			button(lucide.X(), "Close find", closeFind)
		})
	})
}

// findList is every match by screen, and what acts on all of them.
func (a *editorApp) findList() {
	p := appPalette()
	rows := ui.NewMemoFunc(live(func() []findRow { return a.cv.findRows() }), slices.Equal[[]findRow])
	list := ui.List(rows, func(r findRow) string { return r.key }, func(r findRow, _ ui.ListRow) { a.findListRow(r) })
	list.Label("Matches").Style(style.Width(style.Fill), style.Height(live(func() float32 { return findListHeight(rows.Get()) })),
		style.Shrink(1), style.MinHeight(0), style.Padding(0, findListPadding, findListPadding), style.Gap(findRowGap),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border))
	// Stepping keeps the match shown in view.
	ui.Watch(live(func() int { return a.cv.find.current }), func(current, _ int) {
		if i := slices.IndexFunc(rows.Peek(), func(r findRow) bool { return r.match == current }); i >= 0 {
			list.Reveal(i, 0, findRowHeight)
		}
	})
	ui.Row().Style(style.Width(style.Fill), style.Height(findFooterHeight), style.NoShrink(true), style.Padding(0, 12), style.Gap(8), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border)).Children(func() {
		caption := func(text string) {
			components.Text(text).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true), style.NoShrink(true))
		}
		label := ui.NewMemo(live(func() string { return "Select all " + strconv.Itoa(len(a.cv.matchedLayers())) }))
		components.Button("", components.ButtonGhost).Label(label.Get()).Style(style.Height(28), style.Padding(0, 4), style.Radius(6)).
			OnClick(act(func() { a.cv.selectMatches() })).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				navIcon(lucide.MousePointer2(), 14).Style(style.TextColor(p.muted))
				ui.Text(label.Get).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true))
			})
		})
		keys := "Alt+↵"
		if runtime.GOOS == "darwin" {
			keys = "⌥↵"
		}
		caption(keys)
		ui.Spacer().Style(style.Grow(1))
		caption("↵ next")
		caption("⇧↵ previous")
	})
}

func (a *editorApp) findListRow(r findRow) {
	p := appPalette()
	small := func(text string) {
		components.Text(text).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(140), style.Overflow(style.Clip))
	}
	if r.match < 0 {
		ui.Row().Style(style.Width(style.Fill), style.Height(findHeadingHeight), style.Padding(8, 8, 4), style.Align(style.Center)).Children(func() {
			small(r.screen)
			ui.Spacer().Style(style.Grow(1))
			small(strconv.Itoa(r.count))
		})
		return
	}
	shown := live(func() bool { return a.cv.find.current == r.match })
	components.Button("", components.ButtonGhost).Label(r.before+r.found+r.after+", "+r.layer).Selected(shown).TabStop(false).
		Style(style.Width(style.Fill), style.Height(findRowHeight), style.Padding(0, 8), style.Radius(6), style.Justify(style.Start), style.TextAlign(style.Start), style.Checked(style.Background(p.raised))).
		OnClick(act(func() { a.cv.showMatch(r.match) })).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			navIcon(lucide.Type(), 14)
			ui.Spans([]ui.Span{{Text: r.before}, {Text: r.found, Style: style.TextColor(p.accentText)}, {Text: r.after}}).
				Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			small(r.layer)
		})
	})
}
