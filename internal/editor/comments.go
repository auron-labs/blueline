package editor

// comments.go: review comments pinned to layers. They are stored in the
// document's penpoc extension (see pen.Comment) and drawn only as canvas
// chrome, so exports, screenshots and renders never show them.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"penpoc/internal/pen"
)

// commentState is a session's comment UI: the filter, the draft being written
// and the comment last chosen.
type commentState struct {
	filter  string // "open" (default) or "resolved"
	draft   *commentDraft
	focus   string // id of the comment last chosen
	reveal  bool   // the side panel should show the Comments tab
	idx     *layoutIndex
	idxGen  uint64
	layerOf map[string]*pen.Expanded
}

// commentDraft is a comment being written; its anchor is a layer, else a point.
type commentDraft struct {
	nodeID string
	point  *pen.CommentPoint
	text   string
}

// commentLayer resolves a comment's layer anchor against the current layout;
// nil when the layer no longer exists.
func (s *session) commentLayer(nodeID string) *pen.Expanded {
	cs := &s.comments
	if cs.idx == nil || cs.idxGen != s.layoutGen {
		cs.idx, cs.idxGen, cs.layerOf = newLayoutIndex(s.boxes, s.roots), s.layoutGen, map[string]*pen.Expanded{}
	}
	if e, ok := cs.layerOf[nodeID]; ok {
		return e
	}
	e := cs.idx.find(s.doc, nodeID)
	cs.layerOf[nodeID] = e
	return e
}

// commentDetached reports a comment whose layer has been deleted.
func (s *session) commentDetached(c pen.Comment) bool {
	return c.NodeID != "" && s.commentLayer(c.NodeID) == nil
}

// anchorID is how a layer is addressed in a comment: its node id, or an
// instance path for a layer inside an instance.
func (s *session) anchorID(e *pen.Expanded) string {
	if n := s.docNode(e); n != nil {
		return n.ID
	}
	return s.pathOf(e)
}

func (s *session) selectedAnchor() (string, bool) {
	sel := s.selectionNodes()
	if len(sel) != 1 {
		return "", false
	}
	return s.anchorID(sel[0]), true
}

// commentNumber is a comment's pin number: its place in the document's list.
func (s *session) commentNumber(id string) int {
	for i, c := range s.doc.Comments() {
		if c.ID == id {
			return i + 1
		}
	}
	return 0
}

// commentPosition is where a comment's pin sits in document space: the top
// right corner of its layer, or its canvas point. Detached comments and
// comments with no anchor have none.
func (s *session) commentPosition(c pen.Comment) (P, bool) {
	if c.Point != nil {
		return P{c.Point.X, c.Point.Y}, true
	}
	if c.NodeID == "" {
		return P{}, false
	}
	e := s.commentLayer(c.NodeID)
	if e == nil {
		return P{}, false
	}
	b, ok := s.boxes[e]
	return P{b.X + b.W, b.Y}, ok
}

func (s *session) startCommentDraft(nodeID string, point *pen.CommentPoint) {
	s.comments.draft = &commentDraft{nodeID: nodeID, point: point}
	s.comments.reveal, s.showLayers = true, true
}

// saveCommentDraft adds the written comment as the person's.
func (s *session) saveCommentDraft() {
	d := s.comments.draft
	if d == nil || strings.TrimSpace(d.text) == "" {
		return
	}
	c, err := s.ws.AddComment(pen.CommentByPerson, d.text, d.nodeID, d.point)
	if err != nil {
		s.status = err.Error()
		return
	}
	s.comments.draft, s.comments.focus, s.comments.filter = nil, c.ID, "open"
}

// jumpToComment selects the commented layer and centres the view on the pin.
func (s *session) jumpToComment(c pen.Comment) {
	s.comments.focus = c.ID
	if c.NodeID != "" {
		if e := s.commentLayer(c.NodeID); e != nil {
			s.sel = []string{s.pathOf(e)}
			s.reveal = s.sel[0]
		}
	}
	if at, ok := s.commentPosition(c); ok {
		s.panX = s.viewW/2 - at.X*s.zoom
		s.panY = s.viewH/2 - at.Y*s.zoom
	}
}

// commentInfo is a comment as tools report it.
func (s *session) commentInfo(c pen.Comment) map[string]any {
	info := map[string]any{
		"id": c.ID, "number": s.commentNumber(c.ID), "text": c.Text, "author": c.Author,
		"created": c.Created, "resolved": c.Resolved,
	}
	if c.NodeID != "" {
		info["nodeId"] = c.NodeID
		if e := s.commentLayer(c.NodeID); e != nil {
			info["layerName"] = layerName(e)
		} else {
			info["detached"] = true
		}
	}
	if c.Point != nil {
		info["point"] = map[string]any{"x": c.Point.X, "y": c.Point.Y}
	}
	return info
}

func (h *toolHost) listComments(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.FilePath == "" {
		return nil, errors.New("list_comments: filePath required")
	}
	s, err := h.pickOrOpen(turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	s.refresh()
	comments := []map[string]any{}
	for _, c := range s.doc.Comments() {
		comments = append(comments, s.commentInfo(c))
	}
	return map[string]any{"filePath": p.FilePath, "comments": comments}, nil
}

func (h *toolHost) addComment(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
		NodeID   string `json:"nodeId"`
		Text     string `json:"text"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.FilePath == "" || strings.TrimSpace(p.Text) == "" {
		return nil, errors.New("add_comment: filePath and text required")
	}
	s, err := h.pickOrOpen(turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	s.refresh()
	nodeID := strings.TrimSpace(p.NodeID)
	if nodeID != "" && s.commentLayer(nodeID) == nil {
		return nil, fmt.Errorf("add_comment: no layer %q; for a layer inside an instance use \"instanceId/path\"", nodeID)
	}
	apply := func() (any, error) {
		c, err := s.ws.AddComment(pen.CommentByAgent, p.Text, nodeID, nil)
		if err != nil {
			return nil, fmt.Errorf("add_comment: %w", err)
		}
		return map[string]any{"ok": true, "filePath": p.FilePath, "comment": s.commentInfo(c)}, nil
	}
	if turn != nil {
		return h.editInTurn(turn, p.FilePath, s, apply)
	}
	return apply()
}

func (h *toolHost) resolveComment(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath  string `json:"filePath"`
		CommentID string `json:"commentId"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.FilePath == "" || p.CommentID == "" {
		return nil, errors.New("resolve_comment: filePath and commentId required")
	}
	s, err := h.pickOrOpen(turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	apply := func() (any, error) {
		if err := s.ws.SetCommentResolved(p.CommentID, true); err != nil {
			return nil, fmt.Errorf("resolve_comment: %w", err)
		}
		return map[string]any{"ok": true, "filePath": p.FilePath, "commentId": p.CommentID}, nil
	}
	if turn != nil {
		return h.editInTurn(turn, p.FilePath, s, apply)
	}
	return apply()
}
