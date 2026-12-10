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

// PictureCredit is where a found picture came from, in blueline.credit, so
// that it can be credited wherever the design is used. Image is the stored
// file it describes.
type PictureCredit struct {
	Image      string `json:"image"`
	Title      string `json:"title,omitempty"`
	Author     string `json:"author,omitempty"`
	Source     string `json:"source"`
	Licence    string `json:"licence"`
	LicenceURL string `json:"licenceUrl,omitempty"`
}

// PictureCredit returns the credit for n's picture, or false when it has
// none. A credit whose image the node no longer shows, because the picture
// was replaced, does not count.
func (n *Node) PictureCredit() (PictureCredit, bool) {
	data, _ := n.Value("blueline").(map[string]any)
	credit, ok := data["credit"].(map[string]any)
	if !ok {
		return PictureCredit{}, false
	}
	str := func(key string) string { s, _ := credit[key].(string); return s }
	c := PictureCredit{Image: str("image"), Title: str("title"), Author: str("author"), Source: str("source"), Licence: str("licence"), LicenceURL: str("licenceUrl")}
	fills, _ := n.Value("fill").([]any)
	if one, ok := n.Value("fill").(map[string]any); ok {
		fills = []any{one}
	}
	for _, f := range fills {
		if paint, _ := f.(map[string]any); paint["type"] == "image" && paint["url"] == c.Image {
			return c, true
		}
	}
	return PictureCredit{}, false
}
