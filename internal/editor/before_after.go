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

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// compareMode lays a before-and-after comparison over one layer. After is the
// design as it is; before is the design as it was before the undo step back
// steps before the latest, and so before every change since. One step past the
// undo history, before is the version saved before the design opened. In a
// review of an agent's changes, before is the design as the turn found it.
type compareMode struct {
	noMode
	path     string // expanded path of the layer compared, "" when not comparing
	back     int
	label    string // names the state before shows
	before   *ble.Document
	laid     *ble.LaidOut
	position float32 // the divider, from 0 to 100

	review   *changeReview // nil outside a review
	fit      bool          // the next drawn frame brings the layer into view
	checked  uint64        // layout version reverted was read at, plus one
	reverted bool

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
	d.KeepView(cv.Doc)
	m := &cv.compare
	m.back, m.label, m.before = back, label, d
	m.laid = d.Layout(cv.Measurer())
	m.beforeScene = sceneCache{}
	return true
}

// comparedBox is where the compared layer is and, for one that moved, changed
// size or is gone, where it was.
func (cv *canvas) comparedBox() (box ble.Rect, found bool) {
	m := &cv.compare
	if m.laid == nil {
		return box, false
	}
	if e := cv.FindPath(m.path); e != nil {
		box, found = cv.layout().Boxes.At(e), true
	}
	if old := m.laid.ByPath(m.path); old != nil {
		was := m.laid.Boxes.At(old)
		if found {
			return box.Union(was), true
		}
		return was, true
	}
	return box, found
}

// compareOverlay lays the comparison over the compared layer's part of the
// canvas, with a bar to step through earlier changes. It is built in the
// canvas's clipped column, whose origin is the canvas's.
func (a *editorApp) compareOverlay(canvasEl ui.Element) {
	c := ui.Current()
	s := a.cv
	m := &s.compare
	p := palette
	// The comparison ends when its layer is no longer the one thing selected,
	// or something else takes the canvas.
	ui.Watch(live(func() bool {
		chosen := m.review != nil || len(s.Sel) == 1 && s.Sel[0] == m.path && s.FindPath(m.path) != nil
		return chosen && !s.textEdit.active() && !s.pathEdit.active() && !s.crop.active() && !s.present.active()
	}), func(ok, _ bool) {
		if !ok {
			m.stop()
			changed()
		}
	})
	// The part of the canvas the comparison covers: the compared layer's
	// box, which for a layer that moved or changed size shows where it was and
	// where it is, grown about its centre to the comparison's minimum size,
	// and only as much as is on screen, which also bounds the bitmaps' size.
	type cover struct{ x0, y0, x1, y1 float32 }
	covered := func() cover {
		box, found := s.comparedBox()
		if !found {
			return cover{}
		}
		minSide := float64(c.Theme().Space(20)) / s.zoom
		if box.W < minSide {
			box.X, box.W = box.X-(minSide-box.W)/2, minSide
		}
		if box.H < minSide {
			box.Y, box.H = box.Y-(minSide-box.H)/2, minSide
		}
		sr := s.scrRect(box)
		return cover{max(sr.X, 0), max(sr.Y, 0), min(sr.X+sr.W, float32(s.viewW)), min(sr.Y+sr.H, float32(s.viewH))}
	}
	// Escape closes the comparison wherever the focus is: stepping to the
	// earliest change disables its button, which drops the focus.
	ui.Shortcut(0, ui.KeyEscape, act(m.stop))
	layer := ui.Box().Key("compare").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).PassThrough(true)
	layer.Children(func() {
		ui.Show(live(func() bool { v := covered(); return v.x1 > v.x0 && v.y1 > v.y0 }), func() {
			// Each side paints the canvas background first, so that before
			// hides after where before is transparent.
			side := func(sc *sceneCache, doc func() *ble.Document, laid func() *ble.LaidOut, gen func() uint64) func() {
				return func() {
					box := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(pt *ui.Painter, r ui.Rect) {
						pt.Fill(r, p.canvas, 0)
						if doc() == nil {
							return
						}
						view := canvasEl.LayoutBounds()
						sc.paint(pt, r, doc(), laid, s.Images(), sceneView{gen: gen(), relaid: gen(), zoom: s.zoom, panX: s.panX + float64(view.X-r.X), panY: s.panY + float64(view.Y-r.Y)})
					})
					ui.Effect(func() {
						revision.Get()
						box.Repaint()
					})
				}
			}
			// A review steps between layers without building this again.
			layerName := "the screen"
			if e := s.FindPath(m.path); e != nil && m.review == nil {
				layerName = e.Node.Name()
			}
			position := bound(func() float32 { return m.position }, func(v float32) { m.position = v })
			cmp := components.ImageCompare(position,
				side(&m.beforeScene, func() *ble.Document { return m.before }, func() *ble.LaidOut { return m.laid }, func() uint64 { return 0 }),
				side(&m.afterScene, func() *ble.Document { return s.Doc }, s.layout, s.LayoutGen),
				components.ImageCompareOptions{BeforeLabel: "Before", AfterLabel: "After", AspectRatio: -1}).
				Label("Compare " + layerName + " with before")
			// The comparison covers the canvas under it, which still pans and zooms.
			cmp.OnScroll(func(ev ui.ScrollEvent) bool {
				v := covered()
				ev.X, ev.Y = ev.X+v.x0, ev.Y+v.y0
				return a.canvasScroll(ev)
			}).OnPinch(func(pc ui.Pinch) {
				v := covered()
				pc.X, pc.Y = pc.X+v.x0, pc.Y+v.y0
				a.canvasPinch(pc)
			}).Style(style.Position(style.Absolute), style.Radius(0), style.Background(p.canvas),
				style.Dynamic(live(func() style.Attr {
					v := covered()
					return style.Of(style.Left(v.x0), style.Top(v.y0), style.Width(v.x1-v.x0), style.Height(v.y1-v.y0))
				})))
		})
		// Inset on both sides to clear the tool strip and stay centred.
		ui.Row().Style(style.Position(style.Absolute), style.Left(64), style.Right(64), style.Top(16), style.Justify(style.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(style.MinWidth(0), style.Height(40), style.Padding(3), style.Gap(2), style.Align(style.Center), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(10)).Children(func() {
				ui.DynamicOn(live(func() *changeReview { return m.review }), func(r *changeReview) {
					if r != nil {
						a.reviewBar()
						return
					}
					components.IconButton(lucide.ChevronLeft(), "Earlier change", components.IconButtonPlain).
						Disabled(live(func() bool { return m.back+1 >= s.compareSteps() })).OnClick(func() { s.compareStep(m.back + 1) })
					ui.Text(live(func() string { return m.label })).Style(style.FontSize(13), style.SingleLine(true), style.MaxWidth(320), style.Padding(0, 6))
					components.IconButton(lucide.ChevronRight(), "Later change", components.IconButtonPlain).
						Disabled(live(func() bool { return m.back == 0 })).OnClick(func() { s.compareStep(m.back - 1) })
				})
				components.IconButton(lucide.X(), "Close comparison", components.IconButtonPlain).OnClick(m.stop)
			})
		})
	})
}
