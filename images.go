package main

// images.go: the document image cache — decodes PNG/JPEG/GIF/WebP-free
// image files referenced by image fills, resolving URLs relative to
// the document and reporting missing dependencies.

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// ImageCache maps image URLs to decoded bitmaps per document.
type ImageCache struct {
	mu    sync.Mutex
	items map[string]*cacheItem
}

type cacheItem struct {
	bmp *ui.Bitmap
	err error
	w   int
	h   int
}

// NewImageCache creates an empty cache.
func NewImageCache() *ImageCache {
	return &ImageCache{items: map[string]*cacheItem{}}
}

// resolve maps a fill/script URL to a filesystem path relative to the
// document directory. Absolute http(s) URLs are not fetched (offline
// native app; remote fills are a missing-dependency report).
func (d *Document) resolveURI(uri string) (string, error) {
	if uri == "" {
		return "", fmt.Errorf("empty uri")
	}
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return "", fmt.Errorf("remote uri %q not fetchable offline", uri)
	}
	uri = strings.TrimPrefix(uri, "file://")
	uri = strings.TrimPrefix(uri, "./")
	if filepath.IsAbs(uri) {
		return filepath.Clean(uri), nil
	}
	return filepath.Join(d.dir, uri), nil
}

// Get returns the decoded image for a URL, or nil on failure.
func (c *ImageCache) Get(d *Document, url string) *ui.Bitmap {
	it := c.lookup(d, url)
	if it == nil {
		return nil
	}
	return it.bmp
}

// Info returns decode status for surfacing missing dependencies.
func (c *ImageCache) Info(d *Document, url string) (w, h int, err error) {
	it := c.lookup(d, url)
	if it == nil {
		return 0, 0, fmt.Errorf("not requested")
	}
	return it.w, it.h, it.err
}

func (c *ImageCache) lookup(d *Document, url string) *cacheItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it, ok := c.items[url]; ok {
		return it
	}
	it := &cacheItem{}
	path, err := d.resolveURI(url)
	if err == nil {
		it.w, it.h, it.bmp, err = decodeImage(path)
	}
	it.err = err
	c.items[url] = it
	return it
}

// decodeImage loads an image file into a ui.Bitmap.
func decodeImage(path string) (w, h int, bmp *ui.Bitmap, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return 0, 0, nil, err
	}
	b := img.Bounds()
	rgba := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			rgba.Set(x, y, img.At(x, y))
		}
	}
	bmp = ui.NewBitmap(rgba)
	return b.Dx(), b.Dy(), bmp, nil
}

// Missing lists image/script/dependency URLs that failed to resolve.
func (d *Document) MissingDependencies(c *ImageCache) []string {
	var out []string
	seen := map[string]bool{}
	d.EachNode(func(n *Node) bool {
		for _, key := range []string{"scriptUri"} {
			if uri := n.Str(key); uri != "" && !seen[uri] {
				seen[uri] = true
				if _, err := d.resolveURI(uri); err != nil {
					out = append(out, uri)
				} else if p, _ := d.resolveURI(uri); fileMissing(p) {
					out = append(out, uri)
				}
			}
		}
		if v, ok := n.get("fill"); ok {
			for _, f := range fillList(v) {
				if m, ok := f.(map[string]any); ok && m["type"] == "image" {
					if uri, _ := m["url"].(string); uri != "" && !seen[uri] {
						seen[uri] = true
						if c != nil {
							if _, _, err := c.Info(d, uri); err != nil {
								out = append(out, uri)
							}
						} else if p, err := d.resolveURI(uri); err != nil || fileMissing(p) {
							out = append(out, uri)
						}
					}
				}
			}
		}
		return true
	})
	return out
}

func fileMissing(p string) bool {
	_, err := os.Stat(p)
	return err != nil
}
