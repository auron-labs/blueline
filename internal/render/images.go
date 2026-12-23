package render

// images.go: the document image cache, which decodes image files referenced
// by image fills, resolving URLs relative to the document, and keeps the
// offscreen layers and rasterised meshes a paint reuses.

import (
	"blueline/internal/ble"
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
	"github.com/jellydator/ttlcache/v3"
	_ "golang.org/x/image/bmp"  // register the BMP decoder with image.Decode
	_ "golang.org/x/image/webp" // register the WebP decoder with image.Decode
)

// ImageCache decodes and caches the bitmap files a document's image fills
// reference, plus the offscreen layers and rasterised meshes painting reuses.
type ImageCache struct {
	mu     sync.Mutex
	items  map[string]*cacheItem
	layers *ttlcache.Cache[layerKey, *ui.Canvas]
	meshes *ttlcache.Cache[string, *ui.Bitmap]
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
	if it := c.layers.Get(key); it != nil {
		if cw, ch := it.Value().Size(); cw == w && ch == h {
			return it.Value()
		}
	}
	cv := ui.NewCanvas(w, h)
	c.layers.Set(key, cv, ttlcache.NoTTL)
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
	return &ImageCache{
		items:  map[string]*cacheItem{},
		layers: ttlcache.New(ttlcache.WithCapacity[layerKey, *ui.Canvas](maxLayers)),
		meshes: ttlcache.New(ttlcache.WithCapacity[string, *ui.Bitmap](maxMeshBitmaps)),
	}
}

// Get returns the decoded image for a URL, or nil on failure.
func (c *ImageCache) Get(d *ble.Document, url string) *ui.Bitmap {
	return c.lookup(d, url).bmp
}

// Info reports the pixel size of the image at url and any decode error.
func (c *ImageCache) Info(d *ble.Document, url string) (w, h int, err error) {
	it := c.lookup(d, url)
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
