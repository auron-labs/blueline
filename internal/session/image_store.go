package session

// image_store.go moves the images a design's fills link to into its image
// store.

import (
	"blueline/internal/ble"
	"blueline/internal/imagestore"
	"path"
)

// StoreFillImages moves the image files that image fills on n and its
// descendants link to into the store, pointing the fills at the stored copies.
// A fill is left alone when it is bound to a variable, remote, already stored,
// or names a file that is missing or not a bitmap; those surface as missing
// files when the design is opened. Nothing is stored for an unsaved design.
func (s *Session) StoreFillImages(d *ble.Document, n *ble.Node) {
	s.storeFillImages(d, n, func(uri string) bool { return !imagestore.IsURL(uri) })
}

// AdoptStoredImages copies into the design's own store the images that fills
// on n and its descendants take from another folder's store, as layers pasted
// from a design there do. Other links are left as they are.
func (s *Session) AdoptStoredImages(d *ble.Document, n *ble.Node) {
	s.storeFillImages(d, n, func(uri string) bool {
		dir, name := path.Split(path.Clean(uri))
		return !imagestore.IsURL(uri) && imagestore.IsURL(path.Join(path.Base(dir), name))
	})
}

// storeFillImages stores the files of the image fills that wanted accepts.
func (s *Session) storeFillImages(d *ble.Document, n *ble.Node, wanted func(uri string) bool) {
	if d.Dir() == "" {
		return
	}
	n.Each(func(node *ble.Node) bool {
		value, ok := node.Get("fill")
		if !ok {
			return true
		}
		changed := false
		for i, paint := range ble.FillList(value) {
			m, _ := paint.(map[string]any)
			uri, _ := m["url"].(string)
			if m["type"] != ble.PaintImageType || uri == "" || !wanted(uri) {
				continue
			}
			if _, bound := ble.VarName(uri); bound {
				continue
			}
			src, err := d.ResolveURI(uri)
			if err != nil {
				continue
			}
			stored, _, err := imagestore.StoreFile(d.Dir(), src)
			if err != nil {
				continue
			}
			value = ble.UpdateFill(value, i, func(p map[string]any) { p["url"] = stored })
			changed = true
		}
		if changed {
			node.Set("fill", value)
		}
		return true
	})
}
