package editor

// before_after.go: comparing a layer with how it looked before an earlier
// change, split by a divider dragged across it.

import (
	"blueline/internal/ble"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/auron-labs/mygo-framework/v2/logging"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// compareMode lays a before-and-after comparison over one layer. After is the
// design as it is; before is the design as it was before the undo step back
// steps before the latest, and so before every change since. One step past the
// undo history, before is the version saved before the design opened.
type compareMode struct {
	noMode
	path     string // expanded path of the layer compared, "" when not comparing
	back     int
	label    string // names the state before shows
	before   *ble.Document
	laid     *ble.LaidOut
	position float32 // the divider, from 0 to 100

	beforeScene, afterScene sceneCache
}

func (m *compareMode) active() bool { return m.path != "" }

func (m *compareMode) key(*canvas, ui.InputEvent) bool {
	m.stop()
	return true
}

func (m *compareMode) stop() { *m = compareMode{} }

// startCompare compares the one selected layer with how it was before the
// latest change.
func (cv *canvas) startCompare() {
	if len(cv.Sel) != 1 || cv.SelectedSection() != nil {
		cv.Status = "Select one layer to compare"
		return
	}
	if cv.compareSteps() == 0 {
		cv.Status = "No earlier changes to compare with"
		return
	}
	cv.compare.stop()
	cv.compare.path, cv.compare.position = cv.Sel[0], 50
	if !cv.compareStep(0) {
		cv.compare.stop()
	}
}

// compareSteps counts the earlier states a comparison can show: one per undo
// step, and the version saved before the design opened.
func (cv *canvas) compareSteps() int {
	n := cv.WS.UndoDepth()
	if cv.savedVersion != nil {
		n++
	}
	return n
}

// compareStep makes before the design as it was before the undo step back
// steps before the latest, or the saved version one step past the undo
// history, and reports whether it could.
func (cv *canvas) compareStep(back int) bool {
	label, d, err := cv.WS.UndoBefore(back)
	switch {
	case errors.Is(err, ble.ErrNoStep):
		if back != cv.WS.UndoDepth() || cv.savedVersion == nil {
			return false
		}
		label = cv.savedVersion.label
		snapshot, err := cv.savedVersion.read()
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "canvas.compareStep", "editor", fmt.Errorf("history: read the version before opening: %w", err))
			cv.Status = "This version could not be opened."
			return false
		}
		if d, err = ble.Parse(bytes.NewReader(snapshot), cv.Doc.Dir()); err != nil {
			cv.Status = fmt.Sprintf("Cannot show this earlier state with the current libraries: %v", err)
			return false
		}
	case err != nil:
		cv.Status = fmt.Sprintf("Cannot show this earlier state with the current libraries: %v", err)
		return false
	default:
		label = "Before: " + label
	}
	d.KeepViewThemes(cv.Doc)
	m := &cv.compare
	m.back, m.label, m.before = back, label, d
	m.laid = d.Layout(cv.Measurer())
	m.beforeScene = sceneCache{}
	return true
}

// compareOverlay lays the comparison over the compared layer's part of the
// canvas, with a bar to step through earlier changes. It is built in the
// canvas's clipped column, whose origin is the canvas's.
func (a *editorApp) compareOverlay(c *ui.Context, canvasEl ui.Element) {
	s := a.cv
	m := &s.compare
	if len(s.Sel) != 1 || s.Sel[0] != m.path || s.textEdit.active() || s.pathEdit.active() || s.crop.active() || s.present.active() {
		m.stop()
		return
	}
	e := s.FindPath(m.path)
	if e == nil {
		m.stop()
		return
	}
	// A layer that moved or changed size shows where it was and where it is.
	box := s.layout().Boxes[e]
	if old := m.laid.ByPath(m.path); old != nil {
		box = box.Union(m.laid.Boxes[old])
	}
	// Grow a layer smaller than the comparison's minimum size about its
	// centre, so the comparison stays over it.
	minSide := float64(c.Theme().Space(20)) / s.zoom
	if box.W < minSide {
		box.X, box.W = box.X-(minSide-box.W)/2, minSide
	}
	if box.H < minSide {
		box.Y, box.H = box.Y-(minSide-box.H)/2, minSide
	}
	// Only the part on screen, which also bounds the bitmaps' size.
	sr := s.scrRect(box)
	x0, y0 := max(sr.X, 0), max(sr.Y, 0)
	x1, y1 := min(sr.X+sr.W, float32(s.viewW)), min(sr.Y+sr.H, float32(s.viewH))
	p := appPalette(c)
	// One layer holds the comparison and its bar, so Escape closes it while
	// the focus is in either.
	layer := ui.Box(c.Key("compare")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough()
	if layer.Shortcut(0, ui.KeyEscape) {
		m.stop()
		return
	}
	layer.Children(func() {
		if x1 > x0 && y1 > y0 {
			// Each side paints the canvas background first, so that before
			// hides after where before is transparent.
			side := func(sc *sceneCache, d *ble.Document, layout func() *ble.LaidOut, gen uint64) func() {
				return func() {
					ui.Box(c).Fill().Draw(func(pt *ui.Painter, r ui.Rect) {
						pt.Fill(r, p.canvas, 0)
						view := canvasEl.LayoutBounds()
						sc.paint(pt, r, d, layout, s.Images(), gen, s.zoom, s.panX+float64(view.X-r.X), s.panY+float64(view.Y-r.Y))
					})
				}
			}
			laid := m.laid
			cmp := components.ImageCompare(c.Key("comparison"), &m.position,
				side(&m.beforeScene, m.before, func() *ble.LaidOut { return laid }, 0),
				side(&m.afterScene, s.Doc, s.layout, s.LayoutGen()),
				components.ImageCompareOptions{BeforeLabel: "Before", AfterLabel: "After", AspectRatio: -1}).
				Label("Compare " + e.Node.Label() + " with before")
			cmp.Absolute().Left(x0).Top(y0).Width(x1 - x0).Height(y1 - y0).Radius(0).Background(p.canvas).
				// The comparison covers the canvas under it, which still pans and zooms.
				HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind != ui.InputScroll && ev.Kind != ui.InputZoom {
						return false
					}
					ev.X, ev.Y = ev.X+x0, ev.Y+y0
					return a.canvasInput(c, ev)
				})
		}
		ui.Row(c).Absolute().Left(0).Right(0).Top(16).Justify(ui.Center).PassThrough().Children(func() {
			ui.Row(c).Height(40).Padding(3).Gap(2).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).Radius(10).Children(func() {
				components.IconButton(c, lucide.ChevronLeft(), "Earlier change", components.IconButtonPlain).
					Disabled(m.back+1 >= s.compareSteps()).OnClick(func() { s.compareStep(m.back + 1) })
				components.Text(c, m.label).FontSize(13).SingleLine().MaxWidth(320).Padding(0, 6)
				components.IconButton(c, lucide.ChevronRight(), "Later change", components.IconButtonPlain).
					Disabled(m.back == 0).OnClick(func() { s.compareStep(m.back - 1) })
				components.IconButton(c, lucide.X(), "Close comparison", components.IconButtonPlain).OnClick(m.stop)
			})
		})
	})
}
