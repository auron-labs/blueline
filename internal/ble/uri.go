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
func (d *Document) ResolveURI(uri string) (string, error) {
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
	return filepath.Join(d.dir, uri), nil
}

// ImageURI resolves string-token aliases in the final value's source directory.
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

// CanonicalDocumentPath normalizes a document path so identity survives
// lexical differences (relative spelling, symlinks). A path that no longer
// exists keeps its place: symlinks are resolved in its nearest existing
// ancestor.
func CanonicalDocumentPath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	rest := ""
	for dir := abs; ; {
		parent := filepath.Dir(dir)
		rest = filepath.Join(filepath.Base(dir), rest)
		if parent == dir {
			break
		}
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Join(resolved, rest)
		}
		dir = parent
	}
	return abs
}

// RebaseImageURLs copies literal fill URLs between document directories.
// Empty toDir produces absolute paths for derived render values.
func RebaseImageURLs(value any, fromDir, toDir string) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			out[key] = RebaseImageURLs(item, fromDir, toDir)
		}
		uri, _ := out["url"].(string)
		_, bound := VarName(uri)
		if out["type"] != "image" || uri == "" || bound {
			return out
		}
		path, err := (&Document{dir: fromDir}).ResolveURI(uri)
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
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = RebaseImageURLs(item, fromDir, toDir)
		}
		return out
	default:
		return value
	}
}
