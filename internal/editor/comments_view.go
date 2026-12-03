package editor

// comments_view.go: the canvas pins, the comment tool and the Comments panel.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

const pinRadius = 10

type commentPin struct {
	id     string
	number int
	x, y   float32
}

// commentPins lays out the pins of open, placed comments; pins sharing a spot
// sit side by side.
func (cv *canvas) commentPins() []commentPin {
	var pins []commentPin
	stacked := map[[2]int]int{}
	for i, c := range cv.Doc.Comments() {
		if c.Resolved {
			continue
		}
		at, ok := cv.commentPosition(c)
		if !ok {
			continue
		}
		key := [2]int{int(math.Round(at.X)), int(math.Round(at.Y))}
		slot := stacked[key]
		stacked[key]++
		sp := cv.toScreen(at)
		pins = append(pins, commentPin{c.ID, i + 1, float32(sp.X) + float32(slot*(2*pinRadius+2)), float32(sp.Y)})
	}
	return pins
}

func (cv *canvas) pinAt(pt P) string {
	pins := cv.commentPins()
	for i := len(pins) - 1; i >= 0; i-- {
		dx, dy := pt.X-float64(pins[i].x), pt.Y-float64(pins[i].y)
		if dx*dx+dy*dy <= (pinRadius+2)*(pinRadius+2) {
			return pins[i].id
		}
	}
	return ""
}

// pressComments handles a press with the comment tool, or on a pin with the
// select tool. It reports whether the press was used.
func (cv *canvas) pressComments(pt P) bool {
	if cv.Tool != session.ToolComment && cv.Tool != session.ToolSelect {
		return false
	}
	if id := cv.pinAt(pt); id != "" {
		cv.comments.focus, cv.comments.reveal, cv.showLayers = id, true, true
		if c, ok := cv.Doc.Comment(id); ok {
			cv.jumpToComment(c)
		}
		return true
	}
	if cv.Tool != session.ToolComment {
		return false
	}
	dp := cv.toDoc(pt)
	if e := cv.hit(dp); e != nil {
		cv.startCommentDraft(cv.AnchorID(e), nil)
	} else {
		cv.startCommentDraft("", &ble.CommentPoint{X: math.Round(dp.X), Y: math.Round(dp.Y)})
	}
	cv.Tool = session.ToolSelect
	return true
}

// drawCommentPins paints the pins, and the spot of a comment being written.
// They are chrome: exports and renders never see them.
func (cv *canvas) drawCommentPins(p *ui.Painter, r ui.Rect) {
	accent := ui.Hex("#087CFA")
	pin := func(x, y float32, label string, fill, ring ui.Color) {
		if x < -pinRadius || y < -pinRadius || x > r.W+pinRadius || y > r.H+pinRadius {
			return
		}
		const d = 2 * pinRadius
		p.Fill(ui.Rect{X: x - pinRadius - 1.5, Y: y - pinRadius - 1.5, W: d + 3, H: d + 3}, ring, pinRadius+1.5)
		p.Fill(ui.Rect{X: x - pinRadius, Y: y - pinRadius, W: d, H: d}, fill, pinRadius)
		span := ui.Span{Text: label, Size: 10, Font: "Inter", Color: ui.RGB(255, 255, 255)}
		w, h := p.MeasureText(0, span)
		p.RichText(x-w/2, y-h/2, 0, span)
	}
	for _, pin2 := range cv.commentPins() {
		ring := ui.RGB(255, 255, 255)
		if pin2.id == cv.comments.focus {
			ring = ui.RGB(32, 36, 48)
		}
		pin(pin2.x, pin2.y, strconv.Itoa(pin2.number), accent, ring)
	}
	if d := cv.comments.draft; d != nil {
		if at, ok := cv.commentPosition(ble.Comment{NodeID: d.nodeID, Point: d.point}); ok {
			sp := cv.toScreen(at)
			pin(float32(sp.X), float32(sp.Y), "+", ui.RGBA(8, 124, 250, 0.7), ui.RGB(255, 255, 255))
		}
	}
}

func (cv *canvas) commentsCount() int {
	n := 0
	for _, c := range cv.Doc.Comments() {
		if !c.Resolved {
			n++
		}
	}
	return n
}

func (cv *canvas) commentWhere(c ble.Comment) string {
	switch {
	case c.NodeID == "":
		if c.Point != nil {
			return "On the canvas"
		}
		return "On the design"
	case cv.commentDetached(c):
		return "Layer removed"
	}
	return "On " + cv.CommentLayer(c.NodeID).Name()
}

func (a *editorApp) commentsPanel(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	open, done := s.commentsCount(), len(s.Doc.Comments())-s.commentsCount()
	showing := s.comments.filter
	if showing == "" {
		showing = "open"
	}
	ui.Scroll(c.Key("sidebar-comments")).Label("Comments").Grow(1).FillWidth().Padding(16).Gap(8).Children(func() {
		components.Text(c, "Comments").FontSize(12).TextColor(p.tertiary)
		a.commentComposer(c)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			for _, f := range []struct {
				key, label string
				n          int
			}{{"open", "Open", open}, {"resolved", "Resolved", done}} {
				variant := components.ButtonGhost
				if showing == f.key {
					variant = components.ButtonSecondary
				}
				components.Button(c.Key("comment-filter-"+f.key), fmt.Sprintf("%s · %d", f.label, f.n), variant).Label(f.label+" comments").Height(28).Padding(0, 16).
					OnClick(func() { s.comments.filter = f.key })
			}
		})
		shown := 0
		now := time.Now()
		for _, cm := range s.Doc.Comments() {
			if cm.Resolved != (showing == "resolved") {
				continue
			}
			shown++
			a.commentRow(c, cm, now)
		}
		if shown == 0 {
			msg := "No open comments. Use the Comment tool to pin one to a layer or the canvas."
			if showing == "resolved" {
				msg = "No resolved comments."
			}
			components.Text(c, msg).Wrap().TextColor(p.muted)
		}
	})
}

// commentComposer is the text box for a comment being written, or the button
// that starts one on the selected layer.
func (a *editorApp) commentComposer(c *ui.Context) {
	s := a.cv
	d := s.comments.draft
	if d == nil {
		if id, ok := s.selectedAnchor(); ok {
			components.Button(c, "Comment on selected layer", components.ButtonSecondary).Height(28).FillWidth().
				OnClick(func() { s.startCommentDraft(id, nil) })
		}
		return
	}
	p := appPalette(c)
	ui.Column(c.Key("comment-draft")).FillWidth().Gap(6).Children(func() {
		components.Text(c, "New comment · "+s.commentWhere(ble.Comment{NodeID: d.nodeID, Point: d.point})).FontSize(12).FontWeight(500).TextColor(p.muted)
		ui.TextArea(c.Key("comment-text"), &d.text).Height(70).FontSize(14).FillWidth().Placeholder("Add a comment…").Label("Comment text").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				s.comments.draft = nil
				return true
			})
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c).Grow(1)
			components.Button(c, "Cancel", components.ButtonGhost).Label("Cancel comment").OnClick(func() { s.comments.draft = nil })
			components.Button(c, "Comment", components.ButtonPrimary).Label("Add comment").Disabled(strings.TrimSpace(d.text) == "").OnClick(s.saveCommentDraft)
		})
	})
}

func (a *editorApp) commentRow(c *ui.Context, cm ble.Comment, now time.Time) {
	s := a.cv
	p := appPalette(c)
	number := s.CommentNumber(cm.ID)
	row := ui.Column(c.Key("comment-"+cm.ID)).FillWidth().Gap(8).Padding(8).Radius(6).Border(1, p.border)
	if s.comments.focus == cm.ID {
		row.Border(1, p.accent)
	}
	row.Children(func() {
		who := "Person"
		if cm.Author == ble.CommentByAgent {
			who = "Agent"
		}
		when := ""
		if t, err := time.Parse(time.RFC3339, cm.Created); err == nil {
			when = " · " + relativeTime(t, now)
		}
		components.Text(c, fmt.Sprintf("%d · %s%s", number, who, when)).FontSize(12).FontWeight(500).TextColor(p.muted)
		components.Text(c, cm.Text).FontSize(14).Wrap()
		components.Text(c, s.commentWhere(cm)).FontSize(12).FontWeight(500).TextColor(p.muted)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			_, placed := s.commentPosition(cm)
			components.Button(c.Key("jump"), "Go to", components.ButtonGhost).Label(fmt.Sprintf("Go to comment %d", number)).Height(28).Padding(0, 8).FontSize(14).FontWeight(400).TextColor(p.muted).
				Disabled(!placed).OnClick(func() { s.jumpToComment(cm) })
			resolve := "Resolve"
			if cm.Resolved {
				resolve = "Reopen"
			}
			components.Button(c.Key("resolve"), resolve, components.ButtonSecondary).Label(fmt.Sprintf("%s comment %d", resolve, number)).Height(28).Padding(0, 16).
				OnClick(func() { a.showError(s.WS.SetCommentResolved(cm.ID, !cm.Resolved)) })
			ui.Spacer(c).Grow(1)
			components.IconButton(c.Key("delete"), lucide.Trash(), fmt.Sprintf("Delete comment %d", number), components.IconButtonPlain).Size(28, 28).Border(1, p.border).
				OnClick(func() { a.showError(s.WS.DeleteComment(cm.ID)) })
		})
	})
}

// showError puts a failed edit's error in the status bar.
func (a *editorApp) showError(err error) {
	if err != nil {
		a.cv.Status = err.Error()
	}
}
