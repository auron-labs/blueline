package render

// images.go: the document image cache, which decodes image files referenced
// by image fills, resolving URLs relative to the document, and keeps the
// offscreen layers and rasterised meshes a paint reuses.

import (
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"maquette/internal/mqt"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo/ui"
)

type ImageCache struct {
	mu     sync.Mutex
	items  map[string]*cacheItem
	layers map[layerKey]*ui.Canvas
	meshes map[string]*ui.Bitmap
}

type layerKey struct {
	node  *mqt.Node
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

func NewImageCache() *ImageCache {
	return &ImageCache{items: map[string]*cacheItem{}}
}

// Get returns the decoded image for a URL, or nil on failure.
func (c *ImageCache) Get(d *mqt.Document, url string) *ui.Bitmap {
	it := c.lookup(d, url)
	if it == nil {
		return nil
	}
	return it.bmp
}

func (c *ImageCache) Info(d *mqt.Document, url string) (w, h int, err error) {
	it := c.lookup(d, url)
	if it == nil {
		return 0, 0, errors.New("not requested")
	}
	return it.w, it.h, it.err
}

func (c *ImageCache) lookup(d *mqt.Document, url string) *cacheItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	path, err := d.ResolveURI(url)
	key := path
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
	draw.Draw(rgba, b, img, b.Min, draw.Src)
	bmp = ui.NewBitmap(rgba)
	return b.Dx(), b.Dy(), bmp, nil
}
