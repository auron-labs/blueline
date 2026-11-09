package editor

// html_assets.go: the images and icons an HTML export carries. Images are
// embedded as data URIs or collected as files for an assets folder; icons
// are inline SVG from the bundled Lucide shapes.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// assetsDir is the folder, next to the page, that holds copied images.
const assetsDir = "assets"

// lucideMarkup holds the shapes of every Lucide icon by name, written by
// `go generate ./internal/editor`.
//
//go:embed lucide_markup.json.gz
var lucideMarkup []byte

// lucideShapes returns the SVG shapes (without the svg element) of each icon.
var lucideShapes = sync.OnceValue(func() map[string]string {
	zr, err := gzip.NewReader(bytes.NewReader(lucideMarkup))
	if err != nil {
		return nil
	}
	defer zr.Close()
	var shapes map[string]string
	if err := json.NewDecoder(zr).Decode(&shapes); err != nil {
		return nil
	}
	return shapes
})

// htmlAssets collects the images an export references.
type htmlAssets struct {
	embed    bool
	files    map[string][]byte // output path to bytes, for the assets folder
	added    map[string]htmlAsset
	names    map[string]bool
	warnings []string
}

// htmlAsset is an image already added: the src to write and its size.
type htmlAsset struct {
	src  string
	w, h int
	err  error
}

func newHTMLAssets(embed bool) *htmlAssets {
	return &htmlAssets{embed: embed, files: map[string][]byte{}, added: map[string]htmlAsset{}, names: map[string]bool{}}
}

func (a *htmlAssets) warn(message string) {
	for _, w := range a.warnings {
		if w == message {
			return
		}
	}
	a.warnings = append(a.warnings, message)
}

// add reads an image file and returns the src that references it.
func (a *htmlAssets) add(file string) (src string, w, h int, err error) {
	if known, ok := a.added[file]; ok {
		return known.src, known.w, known.h, known.err
	}
	asset := a.read(file)
	a.added[file] = asset
	return asset.src, asset.w, asset.h, asset.err
}

// addPNG references rendered image data, named by its content so the same
// pixels are stored once.
func (a *htmlAssets) addPNG(data []byte) string {
	sum := sha1.Sum(data)
	name := fmt.Sprintf("mesh-%x.png", sum[:5])
	if known, ok := a.added[name]; ok {
		return known.src
	}
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	if !a.embed {
		file := a.uniqueName(name)
		a.files[path.Join(assetsDir, file)] = data
		src = assetsDir + "/" + file
	}
	a.added[name] = htmlAsset{src: src}
	return src
}

func (a *htmlAssets) read(file string) htmlAsset {
	data, err := os.ReadFile(file)
	if err != nil {
		return htmlAsset{err: fmt.Errorf("%s: %w", filepath.Base(file), unwrapPathError(err))}
	}
	var asset htmlAsset
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		asset.w, asset.h = cfg.Width, cfg.Height
	}
	if a.embed {
		asset.src = "data:" + mimeOf(file, data) + ";base64," + base64.StdEncoding.EncodeToString(data)
		return asset
	}
	name := a.uniqueName(filepath.Base(file))
	a.files[path.Join(assetsDir, name)] = data
	asset.src = assetsDir + "/" + name
	return asset
}

func unwrapPathError(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}

// uniqueName keeps two source images with the same file name apart.
func (a *htmlAssets) uniqueName(name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := name
	for i := 2; a.names[candidate]; i++ {
		candidate = fmt.Sprintf("%s-%d%s", stem, i, ext)
	}
	a.names[candidate] = true
	return candidate
}

func mimeOf(file string, data []byte) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".svg":
		return "image/svg+xml"
	case ".webp":
		return "image/webp"
	}
	return strings.SplitN(http.DetectContentType(data), ";", 2)[0]
}
