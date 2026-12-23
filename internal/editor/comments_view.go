package editor

// comments_view.go: the canvas pins, the comment tool and the Comments panel.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/dustin/go-humanize"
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

func (cv *canvas) pinAt(pt ble.Point) string {
	pins := cv.commentPins()
	for _, pin := range slices.Backward(pins) {
		dx, dy := pt.X-float64(pin.x), pt.Y-float64(pin.y)
		if dx*dx+dy*dy <= (pinRadius+2)*(pinRadius+2) {
			return pin.id
		}
	}
	return ""
}

// pressComments handles a press with the comment tool, or on a pin with the
// select tool. It reports whether the press was used.
func (cv *canvas) pressComments(pt ble.Point) bool {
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
	accent := style.Hex("#087CFA")
	pin := func(x, y float32, label string, fill, ring style.Color) {
		if x < -pinRadius || y < -pinRadius || x > r.W+pinRadius || y > r.H+pinRadius {
			return
		}
		const d = 2 * pinRadius
		p.Fill(ui.Rect{X: x - pinRadius - 1.5, Y: y - pinRadius - 1.5, W: d + 3, H: d + 3}, ring, pinRadius+1.5)
		p.Fill(ui.Rect{X: x - pinRadius, Y: y - pinRadius, W: d, H: d}, fill, pinRadius)
		span := ui.Span{Text: label, Style: style.Of(style.FontSize(10), style.Font("Inter"), style.TextColor(style.RGB(255, 255, 255)))}
		w, h := render.MeasureSpan(span, 0)
		p.RichText(x-w/2, y-h/2, 0, span)
	}
	for _, pin2 := range cv.commentPins() {
		ring := style.RGB(255, 255, 255)
		if pin2.id == cv.comments.focus {
			ring = style.RGB(32, 36, 48)
		}
		pin(pin2.x, pin2.y, strconv.Itoa(pin2.number), accent, ring)
	}
	if d := cv.comments.draft; d != nil {
		if at, ok := cv.commentPosition(ble.Comment{NodeID: d.nodeID, Point: d.point}); ok {
			sp := cv.toScreen(at)
			pin(float32(sp.X), float32(sp.Y), "+", style.RGBA(8, 124, 250, 0.7), style.RGB(255, 255, 255))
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

func (a *editorApp) commentsPanel() {
	p := appPalette()
	ui.ScrollView().Key("sidebar-comments").Label("Comments").Style(style.Grow(1), style.Width(style.Fill), style.Padding(16), style.Gap(8)).Children(func() {
		components.Text("Comments").Style(style.FontSize(12), style.TextColor(p.tertiary))
		a.commentComposer()
		rebuilt(func() {
			s := a.cv
			open, done := s.commentsCount(), len(s.Doc.Comments())-s.commentsCount()
			showing := s.comments.filter
			if showing == "" {
				showing = "open"
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				for _, f := range []struct {
					key, label string
					n          int
				}{{"open", "Open", open}, {"resolved", "Resolved", done}} {
					variant := components.ButtonGhost
					if showing == f.key {
						variant = components.ButtonSecondary
					}
					components.Button(fmt.Sprintf("%s · %d", f.label, f.n), variant).Key("comment-filter-"+f.key).Label(f.label+" comments").Style(style.Height(28), style.Padding(0, 16)).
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
				a.commentRow(cm, now)
			}
			if shown == 0 {
				msg := "No open comments. Use the Comment tool to pin one to a layer or the canvas."
				if showing == "resolved" {
					msg = "No resolved comments."
				}
				components.Text(msg).Style(style.TextColor(p.muted))
			}
		})
	})
}

// composerKey is what the comment composer is built around: nothing, the
// button that starts a comment, or the text box and where its comment goes.
type composerKey struct{ mode, where string }

// commentComposer is the text box for a comment being written, or the button
// that starts one on the selected layer.
func (a *editorApp) commentComposer() {
	ui.DynamicOn(live(func() composerKey {
		s := a.cv
		if d := s.comments.draft; d != nil {
			return composerKey{"draft", s.commentWhere(ble.Comment{NodeID: d.nodeID, Point: d.point})}
		}
		if _, ok := s.selectedAnchor(); ok {
			return composerKey{mode: "start"}
		}
		return composerKey{}
	}), func(k composerKey) {
		s := a.cv
		switch k.mode {
		case "start":
			components.Button("Comment on selected layer", components.ButtonSecondary).Style(style.Height(28), style.Width(style.Fill)).
				OnClick(func() {
					if id, ok := s.selectedAnchor(); ok {
						s.startCommentDraft(id, nil)
					}
				})
		case "draft":
			a.commentDraft(k.where)
		}
	})
}

func (a *editorApp) commentDraft(where string) {
	s := a.cv
	p := appPalette()
	text := func() string {
		if d := s.comments.draft; d != nil {
			return d.text
		}
		return ""
	}
	field := bound(text, func(v string) {
		if d := s.comments.draft; d != nil {
			d.text = v
		}
	})
	ui.Column().Key("comment-draft").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		components.Text("New comment · "+where).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted))
		ui.TextArea(field).Placeholder("Add a comment…").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				s.comments.draft = nil
				return true
			}).Key("comment-text").Style(style.Height(70), style.FontSize(14), style.Width(style.Fill)).Label("Comment text")

		ui.Row().Style(style.Gap(6)).Children(func() {
			ui.Spacer().Style(style.Grow(1))
			components.Button("Cancel", components.ButtonGhost).Label("Cancel comment").OnClick(func() { s.comments.draft = nil })
			components.Button("Comment", components.ButtonPrimary).Label("Add comment").Disabled(live(func() bool { return strings.TrimSpace(text()) == "" })).OnClick(s.saveCommentDraft)
		})
	})
}

func (a *editorApp) commentRow(cm ble.Comment, now time.Time) {
	s := a.cv
	p := appPalette()
	number := s.CommentNumber(cm.ID)
	border := p.border
	if s.comments.focus == cm.ID {
		border = p.accent
	}
	ui.Column().Key("comment-"+cm.ID).Style(style.Width(style.Fill), style.Gap(8), style.Padding(8), style.Radius(6), style.BorderWidth(1), style.BorderColor(border)).Children(func() {
		who := "Person"
		if cm.Author == ble.ByAgent {
			who = "Agent"
		}
		when := ""
		if t, err := time.Parse(time.RFC3339, cm.Created); err == nil {
			when = " · " + relativeTime(t, now)
		}
		components.Text(fmt.Sprintf("%d · %s%s", number, who, when)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted))
		components.Text(cm.Text).Style(style.FontSize(14))
		components.Text(s.commentWhere(cm)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted))
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			_, placed := s.commentPosition(cm)
			components.Button("Go to", components.ButtonGhost).Key("jump").Label(fmt.Sprintf("Go to comment %d", number)).Style(style.Height(28), style.Padding(0, 8), style.FontSize(14), style.FontWeight(400), style.TextColor(p.muted)).
				Disabled(!placed).OnClick(func() { s.jumpToComment(cm) })
			resolve := "Resolve"
			if cm.Resolved {
				resolve = "Reopen"
			}
			components.Button(resolve, components.ButtonSecondary).Key("resolve").Label(fmt.Sprintf("%s comment %d", resolve, number)).Style(style.Height(28), style.Padding(0, 16)).
				OnClick(func() { a.showError(s.WS.SetCommentResolved(cm.ID, !cm.Resolved)) })
			ui.Spacer().Style(style.Grow(1))
			components.IconButton(lucide.Trash(), fmt.Sprintf("Delete comment %d", number), components.IconButtonPlain).Key("delete").Style(style.Width(28), style.Height(28), style.BorderWidth(1), style.BorderColor(p.border)).
				OnClick(func() { a.showError(s.WS.DeleteComment(cm.ID)) })
		})
	})
}

// showError puts a failed edit's error in the status bar.
func (a *editorApp) showError(err error) { a.cv.showError(err) }

// showError puts a failed edit's error in the status bar.
func (cv *canvas) showError(err error) {
	if err != nil {
		cv.Status = err.Error()
	}
}

// replyAges word how long ago a comment or reply was made: "5m ago".
var replyAges = []humanize.RelTimeMagnitude{
	{D: time.Minute, Format: "just now"},
	{D: time.Hour, Format: "%dm ago", DivBy: time.Minute},
	{D: humanize.Day, Format: "%dh ago", DivBy: time.Hour},
	{D: humanize.Week, Format: "%dd ago", DivBy: humanize.Day},
}

func relativeTime(t, now time.Time) string {
	if ago, ok := textfmt.Ago(t, now, replyAges); ok {
		return ago
	}
	return t.Format("Jan 2, 2006")
}
