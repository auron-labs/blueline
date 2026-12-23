package markup

// assets.go: the images and icons the HTML and SVG exports carry. Images are
// embedded as data URIs or collected as files for an assets folder; mesh
// gradients become PNG images; icons are inline SVG whose ids are made
// unique in the page.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/icons"
	"blueline/internal/render"
	"bytes"
	"crypto/sha1" //nolint:gosec // G505: content hash for asset naming, not a security primitive
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the GIF decoder with image.DecodeConfig
	_ "image/jpeg" // register the JPEG decoder with image.DecodeConfig
	"image/png"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/style"
	_ "golang.org/x/image/bmp"  // register the BMP decoder with image.DecodeConfig
	_ "golang.org/x/image/webp" // register the WebP decoder with image.DecodeConfig
)

const assetsDir = "assets"

type exportAssets struct {
	doc      *ble.Document
	embed    bool
	iconSeq  int
	files    map[string][]byte
	added    map[string]exportAsset
	names    map[string]bool
	warnings []string
}

// exportAsset is an image already added: the src to write and its size.
type exportAsset struct {
	src  string
	w, h int
	err  error
}

func newExportAssets(doc *ble.Document, embed bool) *exportAssets {
	return &exportAssets{doc: doc, embed: embed, files: map[string][]byte{}, added: map[string]exportAsset{}, names: map[string]bool{}}
}

func (a *exportAssets) warn(message string) {
	if slices.Contains(a.warnings, message) {
		return
	}
	a.warnings = append(a.warnings, message)
}

func (a *exportAssets) add(file string) (src string, w, h int, err error) {
	if known, ok := a.added[file]; ok {
		return known.src, known.w, known.h, known.err
	}
	asset := a.read(file)
	a.added[file] = asset
	return asset.src, asset.w, asset.h, asset.err
}

// addPNG references rendered image data, named by its content so the same
// pixels are stored once.
func (a *exportAssets) addPNG(data []byte) string {
	sum := sha1.Sum(data) //nolint:gosec // G401: content hash for asset naming, not a security primitive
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
	a.added[name] = exportAsset{src: src}
	return src
}

func (a *exportAssets) read(file string) exportAsset {
	data, err := os.ReadFile(file) //nolint:gosec // G304: file is an image path resolved from the document
	if err != nil {
		return exportAsset{err: fmt.Errorf("%s: %w", filepath.Base(file), unwrapPathError(err))}
	}
	var asset exportAsset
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
	pe := &os.PathError{}
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func (a *exportAssets) uniqueName(name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := name
	for i := 2; a.names[candidate]; i++ {
		candidate = docpath.Numbered(stem, "-", i) + ext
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

// imageSource returns the src for an image paint's url, adding a local file
// to the export's assets.
func (a *exportAssets) imageSource(raw any, t ble.Theme) (src string, w, h int, err error) {
	if v, evalErr := a.doc.Eval(raw, t); evalErr == nil {
		if s, ok := v.(string); ok && (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "data:")) {
			return s, 0, 0, nil
		}
	}
	path, err := a.doc.ImageURI(raw, t)
	if err != nil {
		return "", 0, 0, err
	}
	return a.add(path)
}

func (a *exportAssets) meshSource(paint map[string]any, t ble.Theme) (string, bool) {
	spec := ble.ReadMesh(paint)
	if !spec.Valid() {
		return "", false
	}
	raw := ble.MeshColors(paint, spec)
	colors := make([]style.Color, len(raw))
	for i, c := range raw {
		colors[i], _ = render.EvalColor(a.doc, c, t)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, render.RasterizeMesh(spec, colors)); err != nil {
		a.warn(fmt.Sprintf("mesh gradient: %v", err))
		return "", false
	}
	return a.addPNG(buf.Bytes()), true
}

// iconInner returns artwork for one emitted instance, with fragment ids made
// unique across the export.
func (a *exportAssets) iconInner(drawing icons.Drawing) string {
	a.iconSeq++
	return rewriteXMLIDs(drawing.Inner, "i"+strconv.Itoa(a.iconSeq))
}
