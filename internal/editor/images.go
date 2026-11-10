package editor

// images.go: reports the image and script files a design could not load.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"penpoc/internal/pen"
	"penpoc/internal/render"
)

func missingDependencies(d *pen.Document, roots []*pen.Expanded, c *render.ImageCache) []string {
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
			for _, fill := range pen.FillList(value) {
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

func (s *canvas) reportMissingFiles() {
	missing := missingDependencies(s.Doc, s.layout().Roots, s.Images())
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
