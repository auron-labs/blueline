package session

// image_store.go: the hash-addressed store for bitmaps a design uses. Images
// live in the assets folder beside the design, named by the SHA-256 of their
// bytes, so importing the same picture twice stores it once and a file can be
// removed once no design refers to it.

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

const imageStoreDir = "assets"

var storedImageName = regexp.MustCompile("^" + history.StoredImagePattern + "$")

// StoreImage stores an encoded bitmap in the store beside the document and
// returns the URL to reference it by and its size.
func (s *Session) StoreImage(data []byte) (string, image.Config, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", image.Config{}, fmt.Errorf("read image header: %w", err)
	}
	url, err := s.storeImage(data, format)
	return url, cfg, err
}

// StoreImageFile stores the bitmap at src.
func (s *Session) StoreImageFile(src string) (string, image.Config, error) {
	data, err := os.ReadFile(src) //nolint:gosec // G304: src is the image file the user asked to import
	if err != nil {
		return "", image.Config{}, fmt.Errorf("read %s: %w", src, err)
	}
	url, cfg, err := s.StoreImage(data)
	if err != nil {
		return "", image.Config{}, errors.New("image import: " + err.Error())
	}
	return url, cfg, nil
}

// storeImage writes an encoded image of the given format to the store, once per
// content, and returns its URL.
func (s *Session) storeImage(data []byte, format string) (string, error) {
	dir := s.Doc.Dir()
	if dir == "" {
		return "", errors.New("save the design before importing images")
	}
	sum := sha256.Sum256(data)
	ext := "." + format
	if format == "jpeg" {
		ext = ".jpg"
	}
	name := hex.EncodeToString(sum[:]) + ext
	file := filepath.Join(dir, imageStoreDir, name)
	if _, err := os.Stat(file); err != nil { //nolint:gosec // G703: file is a content hash inside the document's own store
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // G301: the image store is meant to be readable
			return "", fmt.Errorf("create image store: %w", err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil { //nolint:gosec // G306: stored images are meant to be readable
			return "", fmt.Errorf("write %s: %w", file, err)
		}
	}
	return path.Join(imageStoreDir, name), nil
}

// StoreFillImages moves the image files that image fills on n and its
// descendants link to into the store, pointing the fills at the stored copies.
// A fill is left alone when it is bound to a variable, remote, already stored,
// or names a file that is missing or not a bitmap; those surface as missing
// files when the design is opened. Nothing is stored for an unsaved design.
func (s *Session) StoreFillImages(d *ble.Document, n *ble.Node) {
	s.storeFillImages(d, n, func(uri string) bool { return !isStoredImageURL(uri) })
}

// AdoptStoredImages copies into the design's own store the images that fills
// on n and its descendants take from another folder's store, as layers pasted
// from a design there do. Other links are left as they are.
func (s *Session) AdoptStoredImages(d *ble.Document, n *ble.Node) {
	s.storeFillImages(d, n, func(uri string) bool {
		dir, name := path.Split(path.Clean(uri))
		return !isStoredImageURL(uri) && isStoredImageURL(path.Join(path.Base(dir), name))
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
			stored, _, err := s.StoreImageFile(src)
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

func isStoredImageURL(uri string) bool {
	dir, name := path.Split(path.Clean(uri))
	return dir == imageStoreDir+"/" && storedImageName.MatchString(name)
}
