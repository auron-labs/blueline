package ble

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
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

// DesignDirName is the folder inside a project that holds its designs.
const DesignDirName = ".blueline"

// EnclosingDesignDir is dir, or the nearest folder above it, that is a
// .blueline folder, or false when there is none.
func EnclosingDesignDir(dir string) (string, bool) {
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == DesignDirName {
			return dir, true
		}
	}
	return "", false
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
	canonical.Lock()
	hit, ok := canonical.paths[abs]
	canonical.Unlock()
	if ok && time.Since(hit.at) < canonicalFor {
		return hit.path
	}
	resolved := resolveSymlinks(abs)
	canonical.Lock()
	if canonical.paths == nil || len(canonical.paths) >= canonicalMax {
		canonical.paths = map[string]canonicalHit{}
	}
	canonical.paths[abs] = canonicalHit{resolved, time.Now()}
	canonical.Unlock()
	return resolved
}

// canonical remembers recent CanonicalDocumentPath results. Views compare
// paths every frame, and resolving one costs a file system call per folder,
// each a round trip on a network drive. A link changed meanwhile is seen
// within canonicalFor.
var canonical struct {
	sync.Mutex
	paths map[string]canonicalHit
}

type canonicalHit struct {
	path string
	at   time.Time
}

const (
	canonicalFor = 2 * time.Second
	canonicalMax = 4096
)

func resolveSymlinks(abs string) string {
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
