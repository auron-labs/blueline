package session

// image_store.go: the hash-addressed store for bitmaps a design uses. Images
// live in the assets folder beside the design, named by the SHA-256 of their
// bytes, so importing the same picture twice stores it once and a file can be
// removed once no design refers to it.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

const imageStoreDir = "assets"

var storedImageName = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|gif|webp|bmp)$`)

// StoreImage stores an encoded bitmap in the store beside the document and
// returns the URL to reference it by and its size.
func (s *Session) StoreImage(data []byte) (string, image.Config, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", image.Config{}, err
	}
	url, err := s.storeImage(data, format)
	return url, cfg, err
}

// StoreImageFile stores the bitmap at src.
func (s *Session) StoreImageFile(src string) (string, image.Config, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", image.Config{}, err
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
	if _, err := os.Stat(file); err != nil {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return "", err
		}
	}
	return path.Join(imageStoreDir, name), nil
}
