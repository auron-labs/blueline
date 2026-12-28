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
	"runtime"
	"sync"
	"sync/atomic"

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
	node   *ble.Node
	stage  int
	within uint64
}

// maxLayerPixels bounds the offscreen canvases kept, by what they hold; the
// rest are rebuilt on demand. An illustration casting many shadows needs
// hundreds of small ones, and a few layers blurred at full size fit too.
const maxLayerPixels = 64 << 20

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

// cacheItem is one image file. load decodes it once, for whoever asks first,
// and sets the fields below it; anyone else asking waits.
type cacheItem struct {
	load func()
	bmp  *ui.Bitmap
	err  error
	w    int
	h    int
}

func newCacheItem(path string) *cacheItem {
	it := &cacheItem{}
	it.load = sync.OnceFunc(func() { it.w, it.h, it.bmp, it.err = decodeImage(path) })
	return it
}

// NewImageCache returns an empty image cache.
func NewImageCache() *ImageCache {
	return &ImageCache{
		items: map[string]*cacheItem{},
		layers: ttlcache.New(ttlcache.WithMaxCost(maxLayerPixels, func(item ttlcache.CostItem[layerKey, *ui.Canvas]) uint64 {
			w, h := item.Value.Size()
			return uint64(w) * uint64(h) //nolint:gosec // G115: a canvas has positive sides
		})),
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
	key := url
	path, err := d.ResolveURI(url)
	if err == nil {
		path, err = filepath.Abs(path)
		key = path
	}
	c.mu.Lock()
	it := c.items[key]
	if it == nil {
		if err != nil {
			it = &cacheItem{load: func() {}, err: err}
		} else {
			it = newCacheItem(path)
		}
		c.items[key] = it
	}
	c.mu.Unlock()
	it.load()
	return it
}

// has reports whether the image file at the absolute path was asked for.
func (c *ImageCache) has(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[path] != nil
}

// readAhead starts decoding the image files at the absolute paths that were
// not asked for yet, on as many cores as there are.
func (c *ImageCache) readAhead(paths []string) {
	var items []*cacheItem
	c.mu.Lock()
	for _, path := range paths {
		if c.items[path] == nil {
			it := newCacheItem(path)
			c.items[path] = it
			items = append(items, it)
		}
	}
	c.mu.Unlock()
	var next atomic.Int64
	for range min(len(items), runtime.GOMAXPROCS(0)) {
		go func() {
			for i := next.Add(1) - 1; i < int64(len(items)); i = next.Add(1) - 1 {
				items[i].load()
			}
		}()
	}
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
