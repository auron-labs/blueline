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
func (s *canvas) commentPosition(c ble.Comment) (ble.Point, bool) {
	if c.Point != nil {
		return ble.Point{X: c.Point.X, Y: c.Point.Y}, true
	}
	if c.NodeID == "" {
		return ble.Point{}, false
	}
	e := s.CommentLayer(c.NodeID)
	if e == nil {
		return ble.Point{}, false
	}
	b, ok := s.layout().Boxes.Get(e)
	return ble.Point{X: b.X + b.W, Y: b.Y}, ok
}

func (s *canvas) startCommentDraft(nodeID string, point *ble.CommentPoint) {
	s.comments.draft = &commentDraft{nodeID: nodeID, point: point}
	s.comments.reveal, s.showLayers = true, true
}

func (s *canvas) saveCommentDraft() {
	d := s.comments.draft
	if d == nil || strings.TrimSpace(d.text) == "" {
		return
	}
	c, err := s.WS.AddComment(ble.ByPerson, d.text, d.nodeID, d.point)
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.comments.draft, s.comments.focus, s.comments.filter = nil, c.ID, "open"
}

func (s *canvas) jumpToComment(c ble.Comment) {
	s.comments.focus = c.ID
	if c.NodeID != "" {
		if e := s.CommentLayer(c.NodeID); e != nil {
			s.Sel = []string{e.Path()}
			s.reveal = s.Sel[0]
		}
	}
	if at, ok := s.commentPosition(c); ok {
		s.panX = s.viewW/2 - at.X*s.zoom
		s.panY = s.viewH/2 - at.Y*s.zoom
	}
}
