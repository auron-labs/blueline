package render

// images.go: the document image cache, which decodes image files referenced
// by image fills, resolving URLs relative to the document, and keeps the
// offscreen layers and rasterised meshes a paint reuses.

import (
	"blueline/internal/ble"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"  // register the GIF decoder with image.Decode
	_ "image/jpeg" // register the JPEG decoder with image.Decode
	_ "image/png"  // register the PNG decoder with image.Decode
	"os"
	"path/filepath"
	"sync"

	"github.com/auron-labs/mygo/ui"
	_ "golang.org/x/image/bmp"  // register the BMP decoder with image.Decode
	_ "golang.org/x/image/webp" // register the WebP decoder with image.Decode
)

// ImageCache decodes and caches the bitmap files a document's image fills
// reference, plus the offscreen layers and rasterised meshes painting reuses.
type ImageCache struct {
	mu     sync.Mutex
	items  map[string]*cacheItem
	layers map[layerKey]*ui.Canvas
	meshes map[string]*ui.Bitmap
}

type layerKey struct {
	node  *ble.Node
	stage int
}

// maxLayers bounds the offscreen canvases kept; the rest are rebuilt on demand.
const maxLayers = 48

// layer returns the canvas for key of exactly w×h pixels, reusing the last one
// when its size has not changed.
func (c *ImageCache) layer(key layerKey, w, h int) *ui.Canvas {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cv := c.layers[key]; cv != nil {
		if cw, ch := cv.Size(); cw == w && ch == h {
			return cv
		}
	}
	if len(c.layers) >= maxLayers {
		clear(c.layers)
	}
	if c.layers == nil {
		c.layers = map[layerKey]*ui.Canvas{}
	}
	cv := ui.NewCanvas(w, h)
	c.layers[key] = cv
	return cv
}

type cacheItem struct {
	bmp *ui.Bitmap
	err error
	w   int
	h   int
}

// NewImageCache returns an empty image cache.
func NewImageCache() *ImageCache {
	return &ImageCache{items: map[string]*cacheItem{}}
}

// Get returns the decoded image for a URL, or nil on failure.
func (c *ImageCache) Get(d *ble.Document, url string) *ui.Bitmap {
	it := c.lookup(d, url)
	if it == nil {
		return nil
	}
	return it.bmp
}

// Info reports the pixel size of the image at url and any decode error.
func (c *ImageCache) Info(d *ble.Document, url string) (w, h int, err error) {
	it := c.lookup(d, url)
	if it == nil {
		return 0, 0, errors.New("not requested")
	}
	return it.w, it.h, it.err
}

func (c *ImageCache) lookup(d *ble.Document, url string) *cacheItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	path, err := d.ResolveURI(url)
	var key string
	if err != nil {
		key = url
	} else {
		path, err = filepath.Abs(path)
		key = path
	}
	if it, ok := c.items[key]; ok {
		return it
	}
	it := &cacheItem{}
	if err == nil {
		it.w, it.h, it.bmp, err = decodeImage(path)
	}
	it.err = err
	c.items[key] = it
	return it
}

func decodeImage(path string) (w, h int, bmp *ui.Bitmap, err error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is resolved from the document's own image URL
	if err != nil {
		return 0, 0, nil, fmt.Errorf("open image %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("decode image %s: %w", path, err)
	}
	b := img.Bounds()
	rgba := image.NewRGBA(b)
	draw.Draw(rgba, b, img, b.Min, draw.Src)
	bmp = ui.NewBitmap(rgba)
	return b.Dx(), b.Dy(), bmp, nil
}
