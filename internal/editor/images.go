package editor

// images.go: reports the image and script files a design could not load.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func missingDependencies(d *ble.Document, roots []*ble.Expanded, c *render.ImageCache) []string {
	return missingFiles(d, dependenciesOf(d, roots), c)
}

// dependency is a file a design loads: a script's, or an image fill's, with
// the error resolving its URL, if any.
type dependency struct {
	uri   string
	image bool
	err   error
}

// dependenciesOf lists the files d loads, once each: its scripts, then the
// image fills of the laid-out roots.
func dependenciesOf(d *ble.Document, roots []*ble.Expanded) []dependency {
	var out []dependency
	seen := map[string]bool{}
	d.EachNode(func(n *ble.Node) bool {
		if uri := n.Str("scriptUri"); uri != "" && !seen[uri] {
			seen[uri] = true
			out = append(out, dependency{uri: uri})
		}
		return true
	})
	var visit func(*ble.Expanded)
	visit = func(e *ble.Expanded) {
		if value, ok := e.Node.Get("fill"); ok {
			for _, fill := range ble.FillList(value) {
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
				out = append(out, dependency{uri: uri, image: true, err: err})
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

// missingFiles is the URLs of deps that cannot be loaded now.
func missingFiles(d *ble.Document, deps []dependency, c *render.ImageCache) []string {
	var out []string
	for _, dep := range deps {
		if !dep.image {
			if path, err := d.ResolveURI(dep.uri); err != nil || fileMissing(path) {
				out = append(out, dep.uri)
			}
			continue
		}
		err := dep.err
		if err == nil && c != nil {
			_, _, err = c.Info(d, dep.uri)
		}
		if err != nil || fileMissing(dep.uri) {
			out = append(out, dep.uri)
		}
	}
	return out
}

// missingDependencies is missingDependencies for the canvas's design. The
// files it loads are listed again only when the layout changes; whether they
// are there is checked on every call.
func (s *canvas) missingDependencies() []string {
	laid := s.layout()
	if !s.depsSet || s.depsGen != s.LayoutGen() {
		s.deps, s.depsGen, s.depsSet = dependenciesOf(s.Doc, laid.Roots), s.LayoutGen(), true
	}
	return missingFiles(s.Doc, s.deps, s.Images())
}

func (s *canvas) reportMissingFiles() {
	missing := s.missingDependencies()
	if len(missing) == 0 {
		return
	}
	names := make([]string, len(missing))
	for i, uri := range missing {
		names[i] = filepath.Base(uri)
	}
	s.Status = "Missing files: " + strings.Join(names, ", ")
}

func fileMissing(p string) bool {
	_, err := os.Stat(p)
	return err != nil
}
