package editor

// comments.go: review comments pinned to layers. They are stored in the
// document's blueline extension (see ble.Comment) and drawn only as canvas
// chrome, so exports, screenshots and renders never show them.

import (
	"blueline/internal/ble"
	"strings"
)

// commentState is a canvas's comment panel: the filter, the draft being
// written and the comment last chosen.
type commentState struct {
	filter string // "open" (default) or "resolved"
	draft  *commentDraft
	focus  string // id of the comment last chosen
	reveal bool   // the side panel should show the Comments tab
}

// commentDraft is a comment being written; its anchor is a layer, else a point.
type commentDraft struct {
	nodeID string
	point  *ble.CommentPoint
	text   string
}

func (s *canvas) commentDetached(c ble.Comment) bool {
	return c.NodeID != "" && s.CommentLayer(c.NodeID) == nil
}

func (s *canvas) selectedAnchor() (string, bool) {
	sel := s.SelectionNodes()
	if len(sel) != 1 {
		return "", false
	}
	return s.AnchorID(sel[0]), true
}

// commentPosition is where a comment's pin sits in document space: the top
// right corner of its layer, or its canvas point. Detached comments and
// comments with no anchor have none.
func (s *canvas) commentPosition(c ble.Comment) (P, bool) {
	if c.Point != nil {
		return P{c.Point.X, c.Point.Y}, true
	}
	if c.NodeID == "" {
		return P{}, false
	}
	e := s.CommentLayer(c.NodeID)
	if e == nil {
		return P{}, false
	}
	b, ok := s.layout().Boxes[e]
	return P{b.X + b.W, b.Y}, ok
}

func (cv *canvas) startCommentDraft(nodeID string, point *ble.CommentPoint) {
	cv.comments.draft = &commentDraft{nodeID: nodeID, point: point}
	cv.comments.reveal, cv.showLayers = true, true
}

func (s *canvas) saveCommentDraft() {
	d := s.comments.draft
	if d == nil || strings.TrimSpace(d.text) == "" {
		return
	}
	c, err := s.WS.AddComment(ble.CommentByPerson, d.text, d.nodeID, d.point)
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.comments.draft, s.comments.focus, s.comments.filter = nil, c.ID, "open"
}

func (cv *canvas) jumpToComment(c ble.Comment) {
	cv.comments.focus = c.ID
	if c.NodeID != "" {
		if e := cv.CommentLayer(c.NodeID); e != nil {
			cv.Sel = []string{e.Path()}
			cv.reveal = cv.Sel[0]
		}
	}
	if at, ok := cv.commentPosition(c); ok {
		cv.panX = cv.viewW/2 - at.X*cv.zoom
		cv.panY = cv.viewH/2 - at.Y*cv.zoom
	}
}
