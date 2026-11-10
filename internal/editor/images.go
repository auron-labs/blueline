package editor

// images.go: the document image cache — decodes PNG/JPEG/GIF/WebP-free
// image files referenced by image fills, resolving URLs relative to
// the document and reporting missing dependencies.

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// ImageCache maps image URLs to decoded bitmaps per document.
type ImageCache struct {
	mu     sync.Mutex
	items  map[string]*cacheItem
	layers map[layerKey]*ui.Canvas
	meshes map[string]*ui.Bitmap // rasterised mesh gradients by their inputs
}

// layerKey names one offscreen stage of a node's blur.
type layerKey struct {
	node  *pen.Node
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

// NewImageCache creates an empty cache.
func NewImageCache() *ImageCache {
	return &ImageCache{items: map[string]*cacheItem{}}
}

// Get returns the decoded image for a URL, or nil on failure.
func (c *ImageCache) Get(d *pen.Document, url string) *ui.Bitmap {
	it := c.lookup(d, url)
	if it == nil {
		return nil
	}
	return it.bmp
}

// Info returns decode status for surfacing missing dependencies.
func (c *ImageCache) Info(d *pen.Document, url string) (w, h int, err error) {
	it := c.lookup(d, url)
	if it == nil {
		return 0, 0, fmt.Errorf("not requested")
	}
	return it.w, it.h, it.err
}

func (c *ImageCache) lookup(d *pen.Document, url string) *cacheItem {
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
	draw.Draw(rgba, b, img, b.Min, draw.Src)
	bmp = ui.NewBitmap(rgba)
	return b.Dx(), b.Dy(), bmp, nil
}

// missingDependencies lists image/script/dependency URLs that failed to resolve.
func missingDependencies(d *pen.Document, roots []*pen.Expanded, c *ImageCache) []string {
	var out []string
	seen := map[string]bool{}
	d.EachNode(func(n *pen.Node) bool {
		if uri := n.Str("scriptUri"); uri != "" && !seen[uri] {
			seen[uri] = true
			if path, err := d.ResolveURI(uri); err != nil || fileMissing(path) {
				out = append(out, uri)
			}
		}
		return true
	})
	var visit func(*pen.Expanded)
	visit = func(e *pen.Expanded) {
		if value, ok := e.Node.Props["fill"]; ok {
			for _, fill := range fillList(value) {
				m, ok := fill.(map[string]any)
				if !ok || m["type"] != "image" {
					continue
				}
				uri, err := d.ImageURI(m["url"], d.ThemeAt(e))
				if err != nil {
					uri = fmt.Sprint(m["url"])
				}
				if seen[uri] {
					continue
				}
				seen[uri] = true
				if err == nil && c != nil {
					_, _, err = c.Info(d, uri)
				}
				if err != nil || fileMissing(uri) {
					out = append(out, uri)
				}
			}
		}
		for _, child := range e.Children {
			visit(child)
		}
	}
	for _, root := range roots {
		visit(root)
	}
	return out
}

// reportMissingFiles puts the files a design could not load in the status line.
func (s *session) reportMissingFiles() {
	missing := missingDependencies(s.doc, s.roots, s.images)
	if len(missing) == 0 {
		return
	}
	names := make([]string, len(missing))
	for i, uri := range missing {
		names[i] = filepath.Base(uri)
	}
	s.status = "Missing files: " + strings.Join(names, ", ")
}

func fileMissing(p string) bool {
	_, err := os.Stat(p)
	return err != nil
}
