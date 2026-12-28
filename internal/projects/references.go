package projects

// references.go: the files a design names, and keeping those names right when
// files move.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/imagestore"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// rewriteFileRefs is v, the value of the layer property key as decoded from
// JSON, with each file it names, at any depth, replaced by rewrite's result:
// an image's url and a script's scriptUri. v itself is left as it was.
func rewriteFileRefs(key string, v any, rewrite func(string) string) any {
	switch v := v.(type) {
	case string:
		if v != "" && (key == "url" || key == "scriptUri") {
			return rewrite(v)
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, child := range v {
			out[k] = rewriteFileRefs(k, child, rewrite)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = rewriteFileRefs("", child, rewrite)
		}
		return out
	}
	return v
}

// rewriteNodeFiles replaces each image and script file the document's layers
// name with rewrite's result.
func rewriteNodeFiles(doc *ble.Document, rewrite func(string) string) {
	doc.EachNode(func(n *ble.Node) bool {
		for k, v := range maps.Collect(n.Props()) {
			if v != nil { // Set(k, nil) would delete a property that holds an explicit null
				n.Set(k, rewriteFileRefs(k, v, rewrite))
			}
		}
		return true
	})
}

// retarget rewrites the imports, fonts, images and scripts doc names, read
// from oldDir, so that they resolve from newDir. moved says where a named file
// is now; false leaves the name as it is. It reports whether anything changed.
func retarget(doc *ble.Document, oldDir, newDir string, moved func(string) (string, bool)) bool {
	changed := false
	rewrite := func(ref string) string {
		if ref == "" || strings.Contains(ref, "://") {
			return ref
		}
		name := filepath.FromSlash(ref)
		absolute := filepath.IsAbs(name)
		target := filepath.Clean(name)
		if !absolute {
			target = filepath.Join(oldDir, name)
		}
		want, ok := moved(target)
		if !ok || absolute && want == target || !absolute && filepath.Join(newDir, name) == want {
			return ref
		}
		if !absolute {
			rel, err := filepath.Rel(newDir, want)
			if err != nil {
				return ref
			}
			want = rel
		}
		changed = true
		return filepath.ToSlash(want)
	}
	for alias, ref := range doc.Imports {
		doc.Imports[alias] = rewrite(ref)
	}
	if doc.Blueline != nil {
		for i, font := range doc.Blueline.Fonts {
			doc.Blueline.Fonts[i] = rewrite(font)
		}
	}
	rewriteNodeFiles(doc, rewrite)
	return changed
}

// retargetedFile is the content of the design at file with its names
// retargeted, or nil when none changes. A file that does not load is left as
// it is.
func retargetedFile(file, oldDir, newDir string, moved func(string) (string, bool)) ([]byte, error) {
	doc, err := designfile.Load(file)
	if err != nil {
		// A design whose instances need the file that moved no longer loads,
		// though its names can still be rewritten.
		doc, err = loadUnlinked(file)
	}
	if err != nil {
		slog.Warn("references not updated in a design that does not load", "path", file, "error", err)
		return nil, nil
	}
	if !retarget(doc, oldDir, newDir, moved) {
		return nil, nil
	}
	data, err := doc.Bytes()
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", file, err)
	}
	return data, nil
}

func loadUnlinked(file string) (*ble.Document, error) {
	data, err := os.ReadFile(file) //nolint:gosec // G304: a design of the project
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	return ble.ParseUnlinked(data, filepath.Dir(file))
}

func rewriteFile(file string, data []byte) error {
	if err := atomicfile.WriteFile(file, data, 0o644); err != nil {
		return fmt.Errorf("update references in %s: %w", file, err)
	}
	return nil
}

// projectDocuments lists the designs and the vendored library documents of
// the project at root.
func projectDocuments(root string) ([]string, error) {
	files, err := DesignFiles(root)
	if err != nil {
		return nil, err
	}
	vendored, err := os.ReadDir(VendoredDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return files, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list vendored libraries: %w", err)
	}
	for _, lib := range vendored {
		if !lib.IsDir() || strings.HasPrefix(lib.Name(), ".") {
			continue
		}
		dir := filepath.Join(VendoredDir(root), lib.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			slog.Warn("references not updated in a vendored library that cannot be read", "path", dir, "error", err)
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && docpath.IsLibrary(e.Name()) {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
	}
	return files, nil
}

// copyStored gives a design moved from fromDir to toDir its own copy of target
// when that is one of the images or fonts stored beside it, and returns the
// copy. A name it still gave the old folder would break with that folder's
// deletion.
func copyStored(target, fromDir, toDir string) (string, bool) {
	rel, err := filepath.Rel(fromDir, target)
	if err != nil {
		return "", false
	}
	if store, _, _ := strings.Cut(filepath.ToSlash(rel), "/"); store != imagestore.Dir && store != fontsDirName {
		return "", false
	}
	data, err := os.ReadFile(target) //nolint:gosec // G304: a file the design names in its own store
	if err != nil {
		return "", false
	}
	to := filepath.Join(toDir, rel)
	existing, err := os.ReadFile(to) //nolint:gosec // G304: the same place beside the moved design
	switch {
	case err == nil:
		return to, bytes.Equal(existing, data) // never replace a different file
	case errors.Is(err, fs.ErrNotExist):
		if err = os.MkdirAll(filepath.Dir(to), 0o755); err == nil { //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
			err = atomicfile.WriteFile(to, data, 0o644)
		}
	}
	if err != nil {
		slog.Warn("stored file not copied beside a moved design", "path", target, "error", err)
		return "", false
	}
	return to, true
}

// leftBehind says where a design moved from fromDir to toDir finds target: its
// own copy of a stored file, else where the file still is. false means there is
// no file at target.
func leftBehind(target, fromDir, toDir string) (string, bool) {
	if copied, ok := copyStored(target, fromDir, toDir); ok {
		return copied, true
	}
	_, err := os.Stat(target)
	return target, err == nil
}

// RebaseDesign returns data, a design as it was saved in fromDir, naming its
// files from toDir. A file no longer found from fromDir is taken to have moved
// along with the design, so its name is kept.
func RebaseDesign(data []byte, fromDir, toDir string) ([]byte, error) {
	doc, err := ble.Parse(bytes.NewReader(data), fromDir)
	if err != nil {
		return nil, fmt.Errorf("read the design saved in %s: %w", fromDir, err)
	}
	if !retarget(doc, fromDir, toDir, func(target string) (string, bool) { return leftBehind(target, fromDir, toDir) }) {
		return data, nil
	}
	rebased, err := doc.Bytes()
	if err != nil {
		return nil, fmt.Errorf("encode the design saved in %s: %w", fromDir, err)
	}
	return rebased, nil
}

// FollowMovedDesign rewrites what moving the design file from from to to, on
// its own, broke: the names it gives the files it left behind, and the names
// other designs of its project give it. Its stored images and fonts are copied
// along.
func FollowMovedDesign(from, to string) error {
	from, to = docpath.Canonical(from), docpath.Canonical(to)
	files := []string{to}
	if root, ok := RootOf(to); ok {
		all, err := projectDocuments(root)
		if err != nil {
			return err
		}
		files = append(files, slices.DeleteFunc(all, func(f string) bool { return f == to })...)
	}
	_, err := os.Stat(from)
	gone := err != nil // otherwise the move was a copy
	for _, file := range files {
		oldDir := filepath.Dir(file)
		if file == to {
			oldDir = filepath.Dir(from)
		}
		data, err := retargetedFile(file, oldDir, filepath.Dir(file), func(target string) (string, bool) {
			if target == from {
				return to, gone
			}
			if file != to {
				return target, false
			}
			return leftBehind(target, filepath.Dir(from), filepath.Dir(to))
		})
		if err != nil {
			return err
		}
		if data != nil {
			if err := rewriteFile(file, data); err != nil {
				return err
			}
		}
	}
	return nil
}
