package ble

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Who wrote a comment or last set a layer's metadata entry.
const (
	ByPerson = "person"
	ByAgent  = "agent"
)

func knownAuthor(by string) bool { return by == ByPerson || by == ByAgent }

// CommentPoint is a canvas position for a comment that is not attached to a layer.
type CommentPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Comment is review feedback pinned to a layer or a canvas point. It lives in
// the blueline extension, so it never draws. NodeID is a
// node id or an instance descendant path ("card-1/button/label"); a layer that
// has since been deleted leaves the comment detached, not removed.
type Comment struct {
	ID       string        `json:"id"`
	Text     string        `json:"text"`
	Author   string        `json:"author"`
	Created  string        `json:"created"`
	Resolved bool          `json:"resolved,omitempty"`
	NodeID   string        `json:"nodeId,omitempty"`
	Point    *CommentPoint `json:"point,omitempty"`
}

// Comments returns the document's review comments in the order they were
// added. The slice is the document's own: change it through AddComment,
// SetCommentResolved and DeleteComment.
func (d *Document) Comments() []Comment {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.Comments
}

// Comment returns the comment with id, and false when there is none.
func (d *Document) Comment(id string) (Comment, bool) {
	comments := d.Comments()
	if i := slices.IndexFunc(comments, func(c Comment) bool { return c.ID == id }); i >= 0 {
		return comments[i], true
	}
	return Comment{}, false
}

func cloneComments(list []Comment) []Comment {
	out := slices.Clone(list)
	for i := range out {
		if p := out[i].Point; p != nil {
			c := *p
			out[i].Point = &c
		}
	}
	return out
}

func (c Comment) validate() error {
	switch {
	case c.ID == "":
		return errors.New("comment needs an id")
	case strings.TrimSpace(c.Text) == "":
		return fmt.Errorf("comment %s has no text", c.ID)
	case !knownAuthor(c.Author):
		return fmt.Errorf("comment %s has author %q; expected %s or %s", c.ID, c.Author, ByPerson, ByAgent)
	case c.NodeID != "" && c.Point != nil:
		return fmt.Errorf("comment %s is anchored to both a layer and a point", c.ID)
	}
	if _, err := time.Parse(time.RFC3339, c.Created); err != nil {
		return fmt.Errorf("comment %s has an invalid created time: %w", c.ID, err)
	}
	return nil
}

func validateComments(list []Comment) error {
	seen := map[string]bool{}
	for _, c := range list {
		if err := c.validate(); err != nil {
			return err
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate comment id %q", c.ID)
		}
		seen[c.ID] = true
	}
	return nil
}

// AddComment appends a comment anchored to nodeID, else to point, else to
// nothing in particular. The caller checks that nodeID names a layer.
func (w *Workspace) AddComment(author, text, nodeID string, point *CommentPoint) (Comment, error) {
	var added Comment
	err := w.Edit("Add comment", func(d *Document) error {
		d.EnsureBlueline()
		id := newUniqueNames(usedCommentIDs(d.Blueline.Comments)).take("c", len(d.Blueline.Comments)+1, commentID)
		added = Comment{
			ID: id, Text: strings.TrimSpace(text), Author: author,
			Created: time.Now().UTC().Format(time.RFC3339), NodeID: nodeID, Point: point,
		}
		d.Blueline.Comments = append(d.Blueline.Comments, added)
		return nil
	})
	return added, err
}

// SetCommentResolved marks comment id resolved, or reopens it, as one undo
// step. An unknown id is an error.
func (w *Workspace) SetCommentResolved(id string, resolved bool) error {
	label := "Reopen comment"
	if resolved {
		label = "Resolve comment"
	}
	return w.editComment(label, id, func(d *Document, i int) {
		d.Blueline.Comments[i].Resolved = resolved
	})
}

// DeleteComment removes comment id as one undo step. An unknown id is an
// error.
func (w *Workspace) DeleteComment(id string) error {
	return w.editComment("Delete comment", id, func(d *Document, i int) {
		d.Blueline.Comments = slices.Delete(d.Blueline.Comments, i, i+1)
	})
}

func (w *Workspace) editComment(label, id string, fn func(d *Document, i int)) error {
	return w.Edit(label, func(d *Document) error {
		i := slices.IndexFunc(d.Comments(), func(c Comment) bool { return c.ID == id })
		if i < 0 {
			return fmt.Errorf("no comment %q", id)
		}
		fn(d, i)
		return nil
	})
}
