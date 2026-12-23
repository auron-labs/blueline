package session

import (
	"blueline/internal/ble"
	"slices"
)

type commentIndex struct {
	gen     uint64
	layerOf map[string]*ble.Expanded
}

// CommentLayer resolves a comment's layer anchor against the current layout;
// nil when the layer no longer exists.
func (s *Session) CommentLayer(nodeID string) *ble.Expanded {
	cs := &s.commentIndex
	if cs.layerOf == nil || cs.gen != s.layoutGen {
		cs.gen, cs.layerOf = s.layoutGen, map[string]*ble.Expanded{}
	}
	if e, ok := cs.layerOf[nodeID]; ok {
		return e
	}
	e := s.Layout().Find(nodeID)
	cs.layerOf[nodeID] = e
	return e
}

// AnchorID is how a layer is addressed in a comment: its node id, or an
// instance path for a layer inside an instance.
func (s *Session) AnchorID(e *ble.Expanded) string {
	if n := s.DocNode(e); n != nil {
		return n.ID
	}
	return e.Path()
}

// CommentNumber returns the 1-based display number of the comment with id,
// or 0.
func (s *Session) CommentNumber(id string) int {
	return slices.IndexFunc(s.Doc.Comments(), func(c ble.Comment) bool { return c.ID == id }) + 1
}

// CommentInfo returns the comment's fields for the inspector, with its
// number and pinned layer when it has one.
func (s *Session) CommentInfo(c ble.Comment) map[string]any {
	info := map[string]any{
		"id": c.ID, "number": s.CommentNumber(c.ID), "text": c.Text, "author": c.Author,
		"created": c.Created, "resolved": c.Resolved,
	}
	if c.NodeID != "" {
		info["nodeId"] = c.NodeID
		if e := s.CommentLayer(c.NodeID); e != nil {
			info["layerName"] = e.Name()
		} else {
			info["detached"] = true
		}
	}
	if c.Point != nil {
		info["point"] = map[string]any{"x": c.Point.X, "y": c.Point.Y}
	}
	return info
}
