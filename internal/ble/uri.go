package ble

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ResolveURI maps a fill/script URL to a filesystem path relative to the
// document directory. Absolute http(s) URLs are not fetched (offline
// native app; remote fills are a missing-dependency report).
func (d *Document) ResolveURI(uri string) (string, error) { return resolveURI(d.dir, uri) }

func resolveURI(dir, uri string) (string, error) {
	if uri == "" {
		return "", errors.New("empty uri")
	}
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return "", fmt.Errorf("remote uri %q not fetchable offline", uri)
	}
	uri = strings.TrimPrefix(uri, "file://")
	uri = strings.TrimPrefix(uri, "./")
	if filepath.IsAbs(uri) {
		return filepath.Clean(uri), nil
	}
	return filepath.Join(dir, uri), nil
}

// ImageURI resolves an image url value in theme to an absolute file path. A
// url bound to a token is resolved against the folder of the document that
// defines the token.
func (d *Document) ImageURI(raw any, theme Theme) (string, error) {
	value, owner, err := d.evalOwned(raw, theme)
	if err != nil {
		return "", err
	}
	uri, ok := value.(string)
	if !ok {
		return "", errors.New("image url must resolve to a string")
	}
	path, err := owner.ResolveURI(uri)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("absolute path of %s: %w", path, err)
	}
	return abs, nil
}

// rebaseScript keeps a script layer copied from fromDir to toDir naming the
// same file.
func rebaseScript(n *Node, fromDir, toDir string) {
	uri := n.Str("scriptUri")
	if uri == "" || fromDir == "" || toDir == "" || fromDir == toDir || strings.Contains(uri, "://") {
		return
	}
	file := filepath.FromSlash(uri)
	if filepath.IsAbs(file) {
		return
	}
	if rel, err := filepath.Rel(toDir, filepath.Join(fromDir, file)); err == nil {
		n.Set("scriptUri", filepath.ToSlash(rel))
	}
}

// rebaseImageURLs rewrites the literal url of each image paint in value from
// relative to fromDir to relative to toDir, or absolute when toDir is empty.
// Token-bound urls are left as they are.
func rebaseImageURLs(value any, fromDir, toDir string) any {
	return rewriteValue("", value, func(_ string, v any) any {
		out, ok := v.(map[string]any)
		if !ok {
			return v
		}
		uri, _ := out["url"].(string)
		_, bound := VarName(uri)
		if out["type"] != "image" || uri == "" || bound {
			return out
		}
		path, err := resolveURI(fromDir, uri)
		if err != nil {
			return out
		}
		path, err = filepath.Abs(path)
		if err != nil {
			return out
		}
		if toDir != "" {
			if destination, err := filepath.Abs(toDir); err == nil {
				if rel, err := filepath.Rel(destination, path); err == nil {
					path = rel
				}
			}
		}
		out["url"] = filepath.ToSlash(path)
		return out
	})
}
