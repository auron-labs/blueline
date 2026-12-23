package projects

// libraries.go: component libraries vendored into a project. A copy of a
// global library lives in <project>/.blueline/libraries/<slug>/, one level below
// the designs, so design discovery never lists it.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const librariesDirName = "libraries"

// VendoredLibrary is one library copy inside a project. Err is set when its
// folder holds no readable component library.
type VendoredLibrary struct {
	Slug, ID, Name string
	Revision       int
	Dir, Path      string
	Err            error
}

// LibraryInUseError reports the designs that still import a library.
type LibraryInUseError struct {
	Library string
	Designs []string
}

func (e *LibraryInUseError) Error() string {
	return fmt.Sprintf("%s is used by %s; remove it from those designs first", e.Library, strings.Join(e.Designs, ", "))
}

func vendoredDir(root string) string { return filepath.Join(DesignDir(root), librariesDirName) }

// DiscoverLibraries lists the project's vendored libraries by scanning
// .blueline/libraries/*/, sorted by name. A project without any has none.
func DiscoverLibraries(p Project) ([]VendoredLibrary, error) {
	root, err := projectLocation(p.Path)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(vendoredDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list vendored libraries: %w", err)
	}
	var libs []VendoredLibrary
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		libs = append(libs, readVendored(filepath.Join(vendoredDir(root), e.Name())))
	}
	slices.SortStableFunc(libs, func(a, b VendoredLibrary) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return libs, nil
}

func readVendored(dir string) VendoredLibrary {
	lib := VendoredLibrary{Slug: filepath.Base(dir), Name: filepath.Base(dir), Dir: dir}
	entries, err := os.ReadDir(dir)
	if err != nil {
		lib.Err = err
		return lib
	}
	i := slices.IndexFunc(entries, func(e os.DirEntry) bool { return !e.IsDir() && docpath.IsLibrary(e.Name()) })
	if i < 0 {
		lib.Err = fmt.Errorf("no %s file", docpath.LibraryExt)
		return lib
	}
	lib.Path = filepath.Join(dir, entries[i].Name())
	doc, err := parseFile(lib.Path)
	if err != nil {
		lib.Err = err
		return lib
	}
	meta := doc.ComponentLibrary()
	if meta == nil {
		lib.Err = errors.New("not a component library")
		return lib
	}
	lib.ID, lib.Name, lib.Revision = meta.ID, meta.Name, meta.Revision
	return lib
}

func parseFile(path string) (*ble.Document, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is the library file being inspected
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	return ble.Parse(f, filepath.Dir(path))
}

// AddLibrary copies the global library id, with its assets, into the project
// and records where it came from. The folder name is the library's file name,
// de-duplicated when taken. A library the project already holds is refused.
func AddLibrary(p Project, store libraries.Store, id string) (VendoredLibrary, error) {
	root, err := projectLocation(p.Path)
	if err != nil {
		return VendoredLibrary{}, err
	}
	global, doc, err := store.Read(id)
	if err != nil {
		return VendoredLibrary{}, err
	}
	existing, err := DiscoverLibraries(p)
	if err != nil {
		return VendoredLibrary{}, err
	}
	for _, lib := range existing {
		if lib.ID == id {
			return VendoredLibrary{}, fmt.Errorf("%s is already in this project", global.Name)
		}
	}
	if err := Initialize(Project{Path: root}); err != nil {
		return VendoredLibrary{}, err
	}
	libsDir := vendoredDir(root)
	if err := os.MkdirAll(libsDir, 0o700); err != nil {
		return VendoredLibrary{}, fmt.Errorf("create libraries folder: %w", err)
	}
	stage, err := os.MkdirTemp(libsDir, ".vendor-")
	if err != nil {
		return VendoredLibrary{}, fmt.Errorf("stage library copy: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }() // already renamed on success
	if err := libraries.CopyTree(global.Dir, stage); err != nil {
		return VendoredLibrary{}, err
	}
	base := docpath.Title(filepath.Base(global.Path))
	slug := base
	for i := 2; exists(filepath.Join(libsDir, slug)); i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	meta := doc.ComponentLibrary()
	meta.Source = &ble.LibrarySource{ID: meta.ID, Revision: meta.Revision, ContentHash: meta.ContentHash, VendoredAt: time.Now().UTC().Truncate(time.Second)}
	meta.Bindings = nil
	data, err := doc.Bytes()
	if err != nil {
		return VendoredLibrary{}, err
	}
	if err := os.Remove(filepath.Join(stage, filepath.Base(global.Path))); err != nil {
		return VendoredLibrary{}, fmt.Errorf("replace library file: %w", err)
	}
	if err := atomicfile.WriteFile(filepath.Join(stage, slug+docpath.LibraryExt), data, 0o600); err != nil {
		return VendoredLibrary{}, fmt.Errorf("write library file: %w", err)
	}
	dest := filepath.Join(libsDir, slug)
	if err := os.Rename(stage, dest); err != nil {
		return VendoredLibrary{}, fmt.Errorf("install library: %w", err)
	}
	return readVendored(dest), nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// RemoveLibrary deletes a vendored library folder. It refuses, with a
// *LibraryInUseError, while any design in the project still imports it.
func RemoveLibrary(p Project, slug string) error {
	root, err := projectLocation(p.Path)
	if err != nil {
		return err
	}
	if slug == "" || slug != filepath.Base(slug) || strings.HasPrefix(slug, ".") {
		return fmt.Errorf("invalid library folder %q", slug)
	}
	dir := filepath.Join(vendoredDir(root), slug)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("library folder: %w", err)
	}
	users, err := designsImporting(root, dir)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return &LibraryInUseError{Library: readVendored(dir).Name, Designs: users}
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove library folder: %w", err)
	}
	return nil
}

// designsImporting names the project's designs whose imports point into dir.
func designsImporting(root, dir string) ([]string, error) {
	files, err := DesignFiles(root)
	if err != nil {
		return nil, fmt.Errorf("list designs: %w", err)
	}
	var users []string
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // G304: a design of this project
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		var head struct {
			Imports map[string]string `json:"imports"`
		}
		if json.Unmarshal(ble.StripJSONC(data), &head) != nil {
			continue
		}
		for _, rel := range head.Imports {
			if !filepath.IsAbs(rel) {
				rel = filepath.Join(filepath.Dir(file), rel)
			}
			if strings.HasPrefix(filepath.Clean(rel), dir+string(filepath.Separator)) {
				users = append(users, designName(ShortPath(file)))
				break
			}
		}
	}
	return users, nil
}

// LibrariesBoundTo names the project's vendored libraries whose token bindings
// use the design system at systemPath, so deleting or renaming it breaks them.
func LibrariesBoundTo(p Project, systemPath string) ([]string, error) {
	vendored, err := DiscoverLibraries(p)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, lib := range vendored {
		if lib.Err != nil {
			continue
		}
		doc, err := parseFile(lib.Path)
		if err != nil {
			continue
		}
		if meta := doc.ComponentLibrary(); meta.BindingImport != nil && doc.ImportsPath(systemPath) {
			names = append(names, lib.Name+" (library)")
		}
	}
	return names, nil
}
