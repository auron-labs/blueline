// Package libraries manages the global store of component libraries: one
// folder per library under the app data directory, holding a .lib.ble
// document and its assets. The store is its own index; listing scans it.
package libraries

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gosimple/slug"
)

// validID reports whether id is a library id in the form newly created
// libraries get, which also keeps it a safe folder name.
func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.String() == id
}

// Store is a folder of libraries, <Root>/<id>/<slug>.lib.ble.
type Store struct{ Root string }

// DefaultStore is the per-user store under the app data directory.
func DefaultStore() (Store, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return Store{}, err
	}
	return Store{Root: filepath.Join(dir, "libraries")}, nil
}

// Library describes one stored library. Err is set when its folder holds no
// readable library document.
type Library struct {
	ID, Name, Description string
	Revision              int
	ContentHash           string
	Contract              int
	Dir, Path             string
	Modified              time.Time
	Err                   error
}

// CreateWith adds a library with a starter contract in a new folder, after
// configure, when given, has edited the new document, so the library is
// first saved, and sealed at revision 1, with those edits in it.
func (s Store) CreateWith(name string, configure func(*ble.Document) error) (Library, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Library{}, errors.New("enter a library name")
	}
	id := uuid.NewString()
	doc := ble.NewComponentLibrary(id, name)
	if configure != nil {
		if err := configure(doc); err != nil {
			return Library{}, err
		}
	}
	dir := s.dir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Library{}, fmt.Errorf("create library folder: %w", err)
	}
	path := filepath.Join(dir, cmp.Or(slug.Make(name), "library")+docpath.LibraryExt)
	if err := Save(path, doc); err != nil {
		_ = os.RemoveAll(dir)
		return Library{}, err
	}
	return describe(doc, dir, path), nil
}

// Save seals the library (revision and hash change only if its content did)
// and writes it atomically.
func Save(path string, doc *ble.Document) error {
	if doc.ComponentLibrary() == nil {
		return fmt.Errorf("%s is not a component library", filepath.Base(path))
	}
	if _, err := doc.SealComponentLibrary(); err != nil {
		return err
	}
	data, err := doc.Bytes()
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(path, data, 0o600)
}

// List scans the store, sorted by name. A missing store is empty.
func (s Store) List() ([]Library, error) {
	entries, err := os.ReadDir(s.Root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	var libs []Library
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		lib, _, err := s.Read(e.Name())
		if err != nil {
			lib = Library{ID: e.Name(), Name: e.Name(), Dir: s.dir(e.Name()), Err: err}
		}
		libs = append(libs, lib)
	}
	slices.SortStableFunc(libs, func(a, b Library) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return libs, nil
}

// Read loads a library document from the store.
func (s Store) Read(id string) (Library, *ble.Document, error) {
	if !validID(id) {
		return Library{}, nil, fmt.Errorf("invalid library id %q", id)
	}
	dir := s.dir(id)
	path, err := documentPath(dir)
	if err != nil {
		return Library{}, nil, err
	}
	doc, err := parseFile(path)
	if err != nil {
		return Library{}, nil, err
	}
	meta := doc.ComponentLibrary()
	if meta == nil || meta.ID != id {
		return Library{}, nil, fmt.Errorf("%s is not component library %s", filepath.Base(path), id)
	}
	lib := describe(doc, dir, path)
	if fi, err := os.Stat(path); err == nil {
		lib.Modified = fi.ModTime()
	}
	return lib, doc, nil
}

// Delete removes the library's folder, including its assets.
func (s Store) Delete(id string) error {
	if !validID(id) {
		return fmt.Errorf("invalid library id %q", id)
	}
	if _, err := os.Stat(s.dir(id)); err != nil {
		return fmt.Errorf("stat library folder: %w", err)
	}
	if err := os.RemoveAll(s.dir(id)); err != nil {
		return fmt.Errorf("delete library folder: %w", err)
	}
	return nil
}

// Export copies the library folder to dest, which must not exist yet.
func (s Store) Export(id, dest string) error {
	if _, _, err := s.Read(id); err != nil {
		return err
	}
	if err := os.Mkdir(dest, 0o700); errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", dest)
	} else if err != nil {
		return fmt.Errorf("create %s: %w", dest, err)
	}
	return CopyTree(s.dir(id), dest)
}

// Import copies a library folder into the store under its own id. It does
// not replace a library the store already holds.
func (s Store) Import(src string) (Library, error) {
	path, err := documentPath(src)
	if err != nil {
		return Library{}, err
	}
	doc, err := parseFile(path)
	if err != nil {
		return Library{}, err
	}
	meta := doc.ComponentLibrary()
	if meta == nil || !validID(meta.ID) {
		return Library{}, fmt.Errorf("%s is not a component library", filepath.Base(path))
	}
	if _, err := os.Stat(s.dir(meta.ID)); err == nil {
		return Library{}, fmt.Errorf("library %q is already in your libraries", meta.Name)
	}
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return Library{}, fmt.Errorf("create libraries folder: %w", err)
	}
	if err := CopyTree(src, s.dir(meta.ID)); err != nil {
		_ = os.RemoveAll(s.dir(meta.ID))
		return Library{}, err
	}
	lib, _, err := s.Read(meta.ID)
	return lib, err
}

func (s Store) dir(id string) string { return filepath.Join(s.Root, id) }

func describe(doc *ble.Document, dir, path string) Library {
	m := doc.ComponentLibrary()
	return Library{ID: m.ID, Name: m.Name, Description: m.Description, Revision: m.Revision, ContentHash: m.ContentHash, Contract: len(m.Contract), Dir: dir, Path: path}
}

// documentPath is the library document in dir, a library's folder: the first
// design system file by name.
func documentPath(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("find library document: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() && docpath.IsLibrary(e.Name()) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", fmt.Errorf("no %s file in %s", docpath.LibraryExt, dir)
}

// parseFile reads the document at path, resolving what it names from its
// folder.
func parseFile(path string) (*ble.Document, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is a document the caller found in a library or project folder
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return doc, nil
}

// CopyTree copies regular files and directories; links are refused so a
// shared folder cannot pull in files from elsewhere.
func CopyTree(src, dest string) error {
	err := filepath.WalkDir(src, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("resolve %s under %s: %w", path, src, err)
		}
		target := filepath.Join(dest, rel)
		switch {
		case e.IsDir():
			return os.MkdirAll(target, 0o700)
		case !e.Type().IsRegular():
			return fmt.Errorf("%s is not a regular file", path)
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: path comes from walking src itself
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		return os.WriteFile(target, data, 0o600) //nolint:gosec // target stays under dest: rel comes from walking src
	})
	if err != nil {
		return fmt.Errorf("copy %s to %s: %w", src, dest, err)
	}
	return nil
}
