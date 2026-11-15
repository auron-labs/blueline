package toolhost

import (
	"blueline/internal/ble"
	"errors"
	"fmt"
	"strings"
)

func (c *toolCall) listComments() (any, error) {
	const required = "list_comments: filePath required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" {
		return nil, errors.New(required)
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	comments := []map[string]any{}
	for _, comment := range s.Doc.Comments() {
		comments = append(comments, s.CommentInfo(comment))
	}
	return map[string]any{"filePath": p.FilePath, "comments": comments}, nil
}

func (c *toolCall) addComment() (any, error) {
	const required = "add_comment: filePath and text required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		NodeID   string `json:"nodeId"`
		Text     string `json:"text"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || strings.TrimSpace(p.Text) == "" {
		return nil, errors.New(required)
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	nodeID := strings.TrimSpace(p.NodeID)
	if nodeID != "" && s.CommentLayer(nodeID) == nil {
		return nil, fmt.Errorf("add_comment: no layer %q; for a layer inside an instance use \"instanceId/path\"", nodeID)
	}
	apply := func() (any, error) {
		comment, err := s.WS.AddComment(ble.CommentByAgent, p.Text, nodeID, nil)
		if err != nil {
			return nil, fmt.Errorf("add_comment: %w", err)
		}
		return map[string]any{"ok": true, "filePath": p.FilePath, "comment": s.CommentInfo(comment)}, nil
	}
	return c.edit(p.FilePath, s, apply)
}

func (c *toolCall) resolveComment() (any, error) {
	const required = "resolve_comment: filePath and commentId required"
	p, err := decode[struct {
		FilePath  string `json:"filePath"`
		CommentID string `json:"commentId"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || p.CommentID == "" {
		return nil, errors.New(required)
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	apply := func() (any, error) {
		if err := s.WS.SetCommentResolved(p.CommentID, true); err != nil {
			return nil, fmt.Errorf("resolve_comment: %w", err)
		}
		return map[string]any{"ok": true, "filePath": p.FilePath, "commentId": p.CommentID}, nil
	}
	return c.edit(p.FilePath, s, apply)
}
