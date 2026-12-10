package ble

// A picture slot is a rectangle or frame an agent left for a picture it
// cannot supply. blueline.picture holds the art direction: subject,
// distance, light and what to avoid. The slot is filled once the node has
// an image fill.

// PictureSlot returns the slot's art direction, or false when n is not a
// picture slot.
func (n *Node) PictureSlot() (string, bool) {
	if n.Type != "rectangle" && n.Type != "frame" {
		return "", false
	}
	data, _ := n.Value("blueline").(map[string]any)
	direction, ok := data["picture"].(string)
	return direction, ok
}

// EmptyPictureSlot reports a picture slot with no visible image fill, and its
// art direction.
func (d *Document) EmptyPictureSlot(n *Node, t Theme) (string, bool) {
	direction, ok := n.PictureSlot()
	if !ok {
		return "", false
	}
	for _, p := range ResolvePaints(nil, d, n.Value("fill"), t) {
		if p.Kind == ImagePaint {
			return "", false
		}
	}
	return direction, true
}
