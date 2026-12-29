// Package docpath names Blueline's files: which are designs and design
// systems, where a project keeps them, and the one spelling of a document's
// path that identity comparisons use.
package docpath

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jellydator/ttlcache/v3"
)

// The extensions of Blueline's documents. A design system is a document
// whose name ends in LibraryExt, an art file one whose name ends in ArtExt.
const (
	DocumentExt = ".ble"
	LibraryExt  = ".lib.ble"
	ArtExt      = ".art.ble"
)

// DesignDirName is the folder inside a project that holds its designs.
const DesignDirName = ".blueline"

// IsDocument reports whether name is a Blueline document: a design, a design
// system or an art file. Extensions match in any case, as they do on the
// case-insensitive volumes of macOS and Windows.
func IsDocument(name string) bool { return strings.EqualFold(filepath.Ext(name), DocumentExt) }

// IsLibrary reports whether name is a design system document.
func IsLibrary(name string) bool { return hasSuffixFold(name, LibraryExt) }

// IsArt reports whether name is an art file, a document of logos and
// illustrations.
func IsArt(name string) bool { return hasSuffixFold(name, ArtExt) }

// Ext is the document extension name ends in, the whole of ".lib.ble" or
// ".art.ble" for those kinds, or "" for other names.
func Ext(name string) string {
	for _, ext := range []string{LibraryExt, ArtExt, DocumentExt} {
		if hasSuffixFold(name, ext) {
			return ext
		}
	}
	return ""
}

// Title is name without its document extension: "Home" for "Home.ble",
// "Brand" for "Brand.lib.ble" and "Logo" for "Logo.art.ble". Other names are
// returned unchanged.
func Title(name string) string { return name[:len(name)-len(Ext(name))] }

// IsName reports whether name can be one file or folder name in a project on
// any platform: not empty, "." or "..", and free of both path separators.
func IsName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

func hasSuffixFold(s, suffix string) bool {
	return len(s) >= len(suffix) && strings.EqualFold(s[len(s)-len(suffix):], suffix)
}

// Numbered is the i-th of name, name sep 2, name sep 3 and so on: the names
// tried in turn for a file or id that is free.
func Numbered(name, sep string, i int) string {
	if i < 2 {
		return name
	}
	return name + sep + strconv.Itoa(i)
}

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

// Canonical normalizes a document path so identity survives lexical
// differences (relative spelling, symlinks). A path that no longer exists
// keeps its place: symlinks are resolved in its nearest existing ancestor.
func Canonical(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if hit := canonical.Get(abs); hit != nil {
		return hit.Value()
	}
	resolved := resolveSymlinks(abs)
	canonical.Set(abs, resolved, ttlcache.DefaultTTL)
	return resolved
}

// canonical remembers recent Canonical results. Views compare paths every
// frame, and resolving one costs a file system call per folder, each a round
// trip on a network drive. A link changed meanwhile is seen within the TTL.
var canonical = ttlcache.New(
	ttlcache.WithTTL[string, string](2*time.Second),
	ttlcache.WithCapacity[string, string](4096),
	ttlcache.WithDisableTouchOnHit[string, string](),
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
