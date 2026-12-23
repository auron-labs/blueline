package libraries

// vendored.go: component libraries vendored into a project. A copy of a
// global library lives in <project>/.blueline/libraries/<slug>/, one level below
// the designs, so design discovery never lists it.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/projects"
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

// Vendored is one library copy inside a project. Err is set when its
// folder holds no readable component library.
type Vendored struct {
	Slug, ID, Name string
	Revision       int
	Dir, Path      string
	Err            error
}

// InUseError reports the designs that still import a library.
type InUseError struct {
	Library string
	Designs []string
}

func (e *InUseError) Error() string {
	return fmt.Sprintf("%s is used by %s; remove it from those designs first", e.Library, strings.Join(e.Designs, ", "))
}

// DiscoverVendored lists the project's vendored libraries by scanning
// .blueline/libraries/*/, sorted by name. A project without any has none.
func DiscoverVendored(p projects.Project) ([]Vendored, error) {
	root, err := p.Root()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(projects.VendoredDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list vendored libraries: %w", err)
	}
	var libs []Vendored
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		libs = append(libs, readVendored(filepath.Join(projects.VendoredDir(root), e.Name())))
	}
	slices.SortStableFunc(libs, func(a, b Vendored) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return libs, nil
}

func readVendored(dir string) Vendored {
	lib := Vendored{Slug: filepath.Base(dir), Name: filepath.Base(dir), Dir: dir}
	path, err := documentPath(dir)
	if err != nil {
		lib.Err = err
		return lib
	}
	lib.Path = path
	doc, err := designfile.Load(path)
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

// AddToProject copies the global library id, with its assets, into the project
// and records where it came from. The folder name is the library's file name,
// de-duplicated when taken. A library the project already holds is refused.
func AddToProject(p projects.Project, store Store, id string) (Vendored, error) {
	root, err := p.Root()
	if err != nil {
		return Vendored{}, err
	}
	global, doc, err := store.Read(id)
	if err != nil {
		return Vendored{}, err
	}
	existing, err := DiscoverVendored(p)
	if err != nil {
		return Vendored{}, err
	}
	for _, lib := range existing {
		if lib.ID == id {
			return Vendored{}, fmt.Errorf("%s is already in this project", global.Name)
		}
	}
	if err := projects.Initialize(projects.Project{Path: root}); err != nil {
		return Vendored{}, err
	}
	libsDir := projects.VendoredDir(root)
	if err := os.MkdirAll(libsDir, 0o700); err != nil {
		return Vendored{}, fmt.Errorf("create libraries folder: %w", err)
	}
	stage, err := os.MkdirTemp(libsDir, ".vendor-")
	if err != nil {
		return Vendored{}, fmt.Errorf("stage library copy: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }() // already renamed on success
	if err := CopyTree(global.Dir, stage); err != nil {
		return Vendored{}, err
	}
	base := docpath.Title(filepath.Base(global.Path))
	var slug string
	for i := 1; ; i++ {
		slug = docpath.Numbered(base, "-", i)
		if _, err := os.Lstat(filepath.Join(libsDir, slug)); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return Vendored{}, fmt.Errorf("check library folder: %w", err)
		}
	}
	meta := doc.ComponentLibrary()
	meta.Source = &ble.LibrarySource{ID: meta.ID, Revision: meta.Revision, ContentHash: meta.ContentHash, VendoredAt: time.Now().UTC().Truncate(time.Second)}
	meta.Bindings = nil
	data, err := doc.Bytes()
	if err != nil {
		return Vendored{}, err
	}
	if err := os.Remove(filepath.Join(stage, filepath.Base(global.Path))); err != nil {
		return Vendored{}, fmt.Errorf("replace library file: %w", err)
	}
	if err := atomicfile.WriteFile(filepath.Join(stage, slug+docpath.LibraryExt), data, 0o600); err != nil {
		return Vendored{}, fmt.Errorf("write library file: %w", err)
	}
	dest := filepath.Join(libsDir, slug)
	if err := os.Rename(stage, dest); err != nil {
		return Vendored{}, fmt.Errorf("install library: %w", err)
	}
	return readVendored(dest), nil
}

// RemoveFromProject deletes a vendored library folder. It refuses, with a
// *InUseError, while any design in the project still imports it.
func RemoveFromProject(p projects.Project, slug string) error {
	root, err := p.Root()
	if err != nil {
		return err
	}
	if slug == "" || slug != filepath.Base(slug) || strings.HasPrefix(slug, ".") {
		return fmt.Errorf("invalid library folder %q", slug)
	}
	dir := filepath.Join(projects.VendoredDir(root), slug)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("library folder: %w", err)
	}
	users, err := designsImporting(root, dir)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return &InUseError{Library: readVendored(dir).Name, Designs: users}
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove library folder: %w", err)
	}
	return nil
}

// designsImporting names the project's designs whose imports point into dir.
func designsImporting(root, dir string) ([]string, error) {
	files, err := projects.DesignFiles(root)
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
				users = append(users, docpath.Title(projects.ShortPath(file)))
				break
			}
		}
	}
	return users, nil
}

// BoundTo names the project's vendored libraries whose token bindings
// use the design system at systemPath, so deleting or renaming it breaks them.
func BoundTo(p projects.Project, systemPath string) ([]string, error) {
	vendored, err := DiscoverVendored(p)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, lib := range vendored {
		if lib.Err != nil {
			continue
		}
		doc, err := designfile.Load(lib.Path)
		if err != nil {
			continue
		}
		if meta := doc.ComponentLibrary(); meta.BindingImport != nil && doc.ImportsPath(systemPath) {
			names = append(names, lib.Name+" (library)")
		}
	}
	return names, nil
}
