package ble

// mask.go: masks. A shape with `mask: true` inside a frame or group holds the
// layers after it, up to the next mask, to its outline. It paints itself as any
// shape does, so a filled mask is also the ground of what it holds.

import (
	"iter"
	"slices"
)

// CanMask reports whether n is of a type that can mask: a shape with one
// outline.
func (n *Node) CanMask() bool {
	switch n.Type {
	case "rectangle", "ellipse", "polygon", "path":
		return true
	}
	return false
}

// IsMask reports whether e masks the layers after it. A hidden mask holds
// nothing, and neither does a top-level layer.
func (d *Document) IsMask(e *Expanded) bool {
	if e.Parent == nil || !e.Node.Has("mask") || !e.Node.CanMask() {
		return false
	}
	t := d.ThemeAt(e)
	if on, _ := d.EvalBool(e.Node, "mask", t); !on {
		return false
	}
	enabled, ok := d.EvalBool(e.Node, "enabled", t)
	return !ok || enabled
}

// MaskedChildren yields e's children in painting order, each with the sibling
// that masks it, nil for one that shows whole.
func (d *Document) MaskedChildren(e *Expanded) iter.Seq2[*Expanded, *Expanded] {
	return func(yield func(child, mask *Expanded) bool) {
		var mask *Expanded
		for _, child := range e.Children {
			masks := d.IsMask(child)
			if masks {
				mask = nil
			}
			if !yield(child, mask) {
				return
			}
			if masks {
				mask = child
			}
		}
	}
}

// MaskOf is the sibling that masks e, nil when e shows whole.
func (d *Document) MaskOf(e *Expanded) *Expanded {
	if e.Parent == nil {
		return nil
	}
	for child, mask := range d.MaskedChildren(e.Parent) {
		if child == e {
			return mask
		}
	}
	return nil
}

// holdsMask reports whether a child of n is set to mask its siblings, which it
// would do to other layers if n were dissolved.
func (n *Node) holdsMask() bool {
	return slices.ContainsFunc(n.children, func(c *Node) bool { return c.Has("mask") && c.Value("mask") != false })
}
