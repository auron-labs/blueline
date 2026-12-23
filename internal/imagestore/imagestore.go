// Package imagestore is the hash-addressed store for the bitmaps a design
// uses. Images live in the assets folder beside the design, named by the
// SHA-256 of their bytes, so importing the same picture twice stores it once
// and a file can be removed once no design refers to it.
package imagestore

import (
	"blueline/internal/atomicfile"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the GIF decoder with image.DecodeConfig
	_ "image/jpeg" // register the JPEG decoder with image.DecodeConfig
	_ "image/png"  // register the PNG decoder with image.DecodeConfig
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	_ "golang.org/x/image/bmp"  // register the BMP decoder with image.DecodeConfig
	_ "golang.org/x/image/webp" // register the WebP decoder with image.DecodeConfig
)

// Dir is the folder beside a design that holds its stored images.
const Dir = "assets"

// ErrNotImage is data that is not a bitmap the store takes.
var ErrNotImage = errors.New("not a PNG, JPEG, GIF, WebP or BMP image")

// Extensions are the file extensions, without the dot, of the formats the
// store takes, for choosing and importing image files.
func Extensions() []string { return []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"} }

// IsImageFile reports whether path names a file in a format the store takes,
// by its extension.
func IsImageFile(path string) bool {
	return slices.Contains(Extensions(), strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

// NamePattern matches the name of a stored image: the SHA-256 of its bytes
// and the extension of its format. The undo history keeps the images its
// steps name alive, so it finds them with this pattern.
const NamePattern = `[0-9a-f]{64}\.(?:png|jpg|gif|webp|bmp)`

var storedName = regexp.MustCompile("^" + NamePattern + "$")

// IsName reports whether name is the file name of a stored image.
func IsName(name string) bool { return storedName.MatchString(name) }

// IsURL reports whether a design's image URL names a stored image.
func IsURL(uri string) bool {
	dir, name := path.Split(path.Clean(uri))
	return dir == Dir+"/" && IsName(name)
}

// Store writes an encoded bitmap to the store of the design folder dir, once
// per content, and returns the URL to reference it by and its size.
func Store(dir string, data []byte) (string, image.Config, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", image.Config{}, fmt.Errorf("%w: %w", ErrNotImage, err)
	}
	if dir == "" {
		return "", image.Config{}, errors.New("save the design before importing images")
	}
	ext := "." + format
	if format == "jpeg" {
		ext = ".jpg"
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + ext
	if _, err := os.Stat(filepath.Join(dir, Dir, name)); err != nil { //nolint:gosec // G703: name is a content hash inside the design's own store
		if err := Put(dir, name, data); err != nil {
			return "", image.Config{}, err
		}
	}
	return path.Join(Dir, name), cfg, nil
}

// StoreFile stores the bitmap at src.
func StoreFile(dir, src string) (string, image.Config, error) {
	data, err := os.ReadFile(src) //nolint:gosec // G304: src is the image file the user asked to import
	if err != nil {
		return "", image.Config{}, fmt.Errorf("read %s: %w", src, err)
	}
	url, cfg, err := Store(dir, data)
	if err != nil {
		return "", image.Config{}, fmt.Errorf("image import: %w", err)
	}
	return url, cfg, nil
}

// Put writes a stored image's bytes under its name, as when an undo brings
// back a layer whose image was pruned.
func Put(dir, name string, data []byte) error {
	file := filepath.Join(dir, Dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // G301: the image store is meant to be readable
		return fmt.Errorf("create image store: %w", err)
	}
	if err := atomicfile.WriteFile(file, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	return nil
}
