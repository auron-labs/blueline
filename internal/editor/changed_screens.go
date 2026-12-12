package editor

// changed_screens.go outlines the screens an agent turn changed, once the
// person opens the design from the turn's list. Like the selection chrome the
// outlines never reach the document or its exports, and they are not a
// selection: nothing is selected and the inspector stays as it was.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// screenOutlines are the screens outlined on a canvas.
type screenOutlines struct {
	ids []string
	fit bool // the next drawn frame brings them into view
}

// outlineChanged outlines the screens with these ids and brings them into
// view, in place of any outlined before.
func (cv *canvas) outlineChanged(ids []string) {
	cv.outlines = screenOutlines{ids: slices.Clone(ids), fit: len(ids) > 0}
}

func (cv *canvas) clearOutlines() { cv.outlines = screenOutlines{} }

// outlinedScreens are the outlined screens the design still has.
func (cv *canvas) outlinedScreens() []*ble.Expanded {
	if len(cv.outlines.ids) == 0 {
		return nil
	}
	laid := cv.layout()
	var screens []*ble.Expanded
	for _, id := range cv.outlines.ids {
		e := laid.Find(id)
		if e == nil {
			continue
		}
		if _, ok := laid.Boxes[e]; ok {
			screens = append(screens, e)
		}
	}
	return screens
}

func (cv *canvas) zoomFitOutlines() {
	var all ble.Rect
	for i, e := range cv.outlinedScreens() {
		box := cv.layout().Boxes[e]
		if i == 0 {
			all = box
		} else {
			all = all.Union(box)
		}
	}
	if all.W > 0 && all.H > 0 {
		cv.fitRect(all, cv.viewW, cv.viewH)
	}
}

// outlineOutset is how far an outline stands off its screen, which keeps it
// apart from the selection outline touching the frame.
const outlineOutset = 4

var changedSpan = ui.Span{Text: "Changed", Style: style.Of(style.FontSize(11), style.Font("Inter"), style.TextColor(appPalette().accentText))}

// changedWordRoom is the width the word "Changed" takes from the name of a
// screen boardW wide on screen, and zero where there is no room for both.
func changedWordRoom(boardW float32) float32 {
	w, _ := render.MeasureSpan(changedSpan, 0)
	if room := w + 8; boardW-room >= frameLabelMinWidth {
		return room
	}
	return 0
}

// drawOutlines rings each screen and, at the right of its name, says it changed.
func (cv *canvas) drawOutlines(p *ui.Painter, screens []*ble.Expanded) {
	accent := appPalette().accent
	for _, e := range screens {
		box := cv.scrRect(cv.layout().Boxes[e])
		p.Border(ui.Rect{X: box.X - outlineOutset, Y: box.Y - outlineOutset, W: box.W + 2*outlineOutset, H: box.H + 2*outlineOutset}, accent, 1, 6)
		if room := changedWordRoom(box.W); room > 0 {
			render.RichText(p, box.X+box.W-room+8, box.Y-20, room, changedSpan)
		}
	}
}

// outlinesNotice floats over the canvas while screens are outlined, with the
// way to clear them.
func (a *editorApp) outlinesNotice() {
	p := appPalette()
	clearOutlines := act(func() { a.cv.clearOutlines() })
	shown := func() bool { return a.showsCanvas() && len(a.cv.outlinedScreens()) > 0 }
	ui.Show(live(shown), func() {
		ui.Shortcut(0, ui.KeyEscape, clearOutlines)
		ui.Row().Style(style.Position(style.Absolute), style.Left(16), style.Right(16), style.Bottom(24), style.Justify(style.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(style.MinWidth(0), style.Padding(8, 8, 8, 12), style.Gap(12), style.Align(style.Center), style.Background(p.text), style.Radius(8),
				style.Shadow(style.BoxShadow{Y: 6, Blur: 16, Color: style.RGBA(0, 0, 0, .4)})).Children(func() {
				ui.Text(live(func() string {
					return "Outlined " + count(len(a.cv.outlinedScreens()), "screen", "screens") + " the agent changed"
				})).Style(style.FontSize(13), style.TextColor(p.bg), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
				components.Button("Clear", components.ButtonGhost).
					Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.FontSize(13), style.FontWeight(500), style.TextColor(p.bg), style.NoShrink(true), style.Hover(style.Background(p.bg.Alpha(.12)))).
					OnClick(clearOutlines)
			})
		})
	})
}
