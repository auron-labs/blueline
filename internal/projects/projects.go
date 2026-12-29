// Package projects finds, registers and edits the .blueline project folders
// that hold a user's designs.
package projects

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"blueline/internal/penimport"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
)

// DesignDir is the .blueline folder of the project at root, which does not
// exist before the project's first design.
func DesignDir(root string) string { return filepath.Join(root, docpath.DesignDirName) }

// Project is a registered project folder whose .blueline directory holds
// its designs.
type Project struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	LastDesign string `json:"lastDesign,omitempty"`
	// Opened is when the project was last shown in the app; zero for a
	// project registered before it was recorded.
	Opened time.Time `json:"opened,omitzero"`
}

// ForDocument is the registered project whose .blueline folder holds the design at
// path, the innermost when projects nest, or nil.
func ForDocument(registered []Project, path string) *Project {
	var found *Project
	for _, p := range registered {
		p.Path = docpath.Canonical(p.Path)
		if !p.Contains(path) {
			continue
		}
		if found == nil || len(p.Path) > len(found.Path) {
			candidate := p
			found = &candidate
		}
	}
	return found
}

// RootOf is the project folder whose .blueline folder holds the design at
// path, whether or not the project is registered, or false when the design is
// outside any .blueline folder.
func RootOf(path string) (string, bool) {
	dir, ok := docpath.EnclosingDesignDir(filepath.Dir(docpath.Canonical(path)))
	if !ok {
		return "", false
	}
	return filepath.Dir(dir), true
}

// CodeRootOfDir is the folder that holds the code of the project at root for a
// command started in dir: the linked worktree holding dir when the project is
// its repository, else root. Every checkout shares the project's designs, but
// each has its own code.
func CodeRootOfDir(dir, root string) string {
	repo, inGit, err := gitrepo.Find(dir)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "CodeRootOfDir", "projects", err)
	}
	if !inGit || repo.Main != root {
		return root
	}
	return repo.WorkTree
}

// RootOfDir is the project a command started in dir works on: the git
// repository holding dir (the main worktree's folder for a linked worktree,
// so every checkout of a repository shares one project), else the nearest
// folder at or above dir that has a .blueline folder or is a registered
// project, which has none before its first design. It is "" when there is
// none. The search stops at the home folder, whose .blueline is
// appdata.RuntimeDir, not a design folder.
func RootOfDir(dir string) string {
	repo, inGit, err := gitrepo.Find(dir)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "RootOfDir", "projects", err)
	}
	if inGit {
		return repo.Main
	}
	runtimeDir, err := appdata.RuntimeDir()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "RootOfDir", "projects", err)
	}
	registered, err := Load()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "RootOfDir", "projects", fmt.Errorf("find the project of %s: %w", dir, err))
	}
	for DesignDir(dir) != runtimeDir {
		if fi, err := os.Stat(DesignDir(dir)); err == nil && fi.IsDir() {
			return dir
		}
		if canonical := docpath.Canonical(dir); slices.ContainsFunc(registered, func(p Project) bool { return p.Path == canonical }) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// Contains reports whether path names a file inside the project's .blueline
// folder.
func (p Project) Contains(path string) bool {
	_, ok := p.Rel(path)
	return ok
}

// Rel is the slash-separated path inside the project's .blueline folder of the
// file at path, or false when the file is outside it.
func (p Project) Rel(path string) (string, bool) {
	path = docpath.Canonical(path)
	if path == "" {
		return "", false
	}
	root := docpath.Canonical(DesignDir(docpath.Canonical(p.Path)))
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// ShortPath names the design at path for people: its path inside its
// .blueline folder, else its file name.
func ShortPath(path string) string {
	if root, ok := RootOf(path); ok {
		if rel, ok := (Project{Path: root}).Rel(path); ok {
			return rel
		}
	}
	return filepath.Base(path)
}

// Design is one .ble file discovered in a project's design folder.
type Design struct {
	Path string
	Name string
	// Folder is where the file is, slash-separated and relative to .blueline;
	// "" is .blueline itself.
	Folder   string
	Modified time.Time
	Screens  int
	System   bool
	Library  bool // a component library, not a design system to bind to
	Art      bool // an art file; Screens is 0 and Artboards lists its artwork
	// Artboards are an art file's pieces of artwork.
	Artboards []Artboard
	Uses      string   // path of the design system a design is attached to
	Fonts     []string // font family values its text requests, in order of first use
	Metadata  map[string]string
	Err       error
}

// Artboard is one piece of artwork in an art file.
type Artboard struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

func projectsPath() (string, error) {
	d, e := appdata.Dir()
	if e != nil {
		return "", e
	}
	return filepath.Join(d, "projects.json"), nil
}

// Load reads the registered projects, or nil when none are registered yet.
func Load() ([]Project, error) {
	p, e := projectsPath()
	if e != nil {
		return nil, e
	}
	b, e := os.ReadFile(p) //nolint:gosec // G304: p is the app's own projects.json path
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, fmt.Errorf("read %s: %w", p, e)
	}
	var ps []Project
	if e = json.Unmarshal(b, &ps); e != nil {
		return nil, fmt.Errorf("read projects: %w", e)
	}
	return ps, nil
}

// Save writes the registered projects atomically.
func Save(ps []Project) error {
	p, e := projectsPath()
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0o700); e != nil {
		return fmt.Errorf("create app data folder: %w", e)
	}
	return atomicfile.WriteJSON(p, ps, 0o600)
}

func projectLocation(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("choose a project folder")
	}
	p, e := filepath.Abs(strings.TrimSpace(path))
	if e != nil {
		return "", fmt.Errorf("project folder: %w", e)
	}
	p, e = filepath.EvalSymlinks(p)
	if e != nil {
		return "", fmt.Errorf("project folder: %w", e)
	}
	fi, e := os.Stat(p)
	if e != nil {
		return "", fmt.Errorf("project folder: %w", e)
	}
	if !fi.IsDir() {
		return "", errors.New("project location is not a folder")
	}
	return p, nil
}

// Root is the project's folder, absolute and with symlinks resolved. It fails
// when the folder is gone.
func (p Project) Root() (string, error) { return projectLocation(p.Path) }

// Register adds the project folder at path under name, or returns its index
// when the folder is already registered. It makes no .blueline folder: that
// comes with the project's first design.
func Register(ps []Project, name, path string) ([]Project, int, error) {
	p, e := projectLocation(path)
	if e != nil {
		return ps, -1, e
	}
	for i, x := range ps {
		existing, err := projectLocation(x.Path)
		if x.Path == p || (err == nil && existing == p) {
			return ps, i, nil
		}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ps, -1, errors.New("project name is required")
	}
	// Without a design folder yet, the project folder is where it will be made.
	dir := DesignDir(p)
	if _, e = os.Stat(dir); errors.Is(e, fs.ErrNotExist) {
		dir = p
	}
	f, e := os.CreateTemp(dir, ".blueline-write-test-*")
	if e != nil {
		return ps, -1, fmt.Errorf("cannot save designs (check that the location is writable): %w", e)
	}
	n := f.Name()
	e = f.Close()
	if re := os.Remove(n); e == nil {
		e = re
	}
	if e != nil {
		return ps, -1, e
	}
	next := append(append([]Project(nil), ps...), Project{Name: name, Path: p})
	if e = Save(next); e != nil {
		return ps, -1, e
	}
	return next, len(next) - 1, nil
}

// Initialize makes the project's .blueline folder if it is missing.
func Initialize(p Project) error {
	if err := os.MkdirAll(DesignDir(p.Path), 0o755); err != nil { //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
		return fmt.Errorf("cannot create design folder (check that the location is writable): %w", err)
	}
	return nil
}

// Relink points a registered project at a different folder. A project that has
// had a design only moves to a folder with a .blueline folder.
func Relink(ps []Project, index int, path string) ([]Project, error) {
	if index < 0 || index >= len(ps) {
		return ps, errors.New("project no longer exists")
	}
	p, e := projectLocation(path)
	if e != nil {
		return ps, e
	}
	for i, x := range ps {
		if i == index {
			continue
		}
		existing, err := projectLocation(x.Path)
		if x.Path == p || (err == nil && existing == p) {
			return ps, errors.New("folder is already registered")
		}
	}
	fi, e := os.Stat(DesignDir(p))
	switch {
	case errors.Is(e, fs.ErrNotExist) && ps[index].LastDesign == "":
	case e != nil:
		return ps, fmt.Errorf("design folder: %w", e)
	case !fi.IsDir():
		return ps, errors.New("design folder is not a directory")
	}
	next := append([]Project(nil), ps...)
	next[index].Path = p
	if e = Save(next); e != nil {
		return ps, e
	}
	return next, nil
}

// RelPath is the file's slash-separated path inside .blueline, which tells
// apart designs of the same name in different folders.
func (d Design) RelPath() string { return path.Join(d.Folder, filepath.Base(d.Path)) }

// DiscoverDesigns lists the .ble designs in the project's design folder, at
// any depth, by name.
func DiscoverDesigns(p Project) ([]Design, error) {
	var designs []Design
	err := walkDesignFolder(p.Path, func(rel string, entry fs.DirEntry) {
		if !isDesignEntry(entry) {
			return
		}
		file := filepath.Join(DesignDir(p.Path), filepath.FromSlash(rel))
		var d Design
		if fi, err := entry.Info(); err != nil {
			d = Design{Path: file, Name: designName(entry.Name()), Err: err}
		} else {
			d = cachedDesign(file, entry.Name(), fi)
		}
		d.Folder = ParentFolder(rel)
		designs = append(designs, d)
	})
	if err != nil {
		return nil, fmt.Errorf("list designs: %w", err)
	}
	slices.SortStableFunc(designs, func(a, b Design) int { return CompareNames(a.Name, b.Name) })
	return designs, nil
}

// CompareNames orders the names of designs, folders and projects as lists
// show them: ignoring case.
func CompareNames(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }

func designName(file string) string { return docpath.Title(file) }

type designStamp struct {
	modified time.Time
	size     int64
}

type designCacheEntry struct {
	stamp  designStamp
	design Design
}

var (
	designCacheMu sync.Mutex
	designCache   = map[string]designCacheEntry{}
)

// cachedDesign parses a design only when its mtime or size changed since the
// last discovery, so periodic refreshes do not re-parse unchanged files.
func cachedDesign(path, file string, fi os.FileInfo) Design {
	stamp := designStamp{fi.ModTime(), fi.Size()}
	designCacheMu.Lock()
	hit, ok := designCache[path]
	designCacheMu.Unlock()
	if ok && hit.stamp == stamp {
		return hit.design
	}
	d := readDesign(path, file, fi)
	designCacheMu.Lock()
	designCache[path] = designCacheEntry{stamp, d}
	designCacheMu.Unlock()
	return d
}

func readDesign(path, file string, fi os.FileInfo) Design {
	d := Design{Path: path, Name: designName(file), Modified: fi.ModTime()}
	doc, err := designfile.Load(path)
	d.Err = err
	if err != nil {
		return d
	}
	d.System = doc.DesignSystem() != nil
	d.Metadata = doc.Metadata()
	d.Library = doc.ComponentLibrary() != nil
	if doc.Blueline != nil && doc.Imports[doc.Blueline.DesignSystemAlias] != "" {
		d.Uses = doc.ImportPath(doc.Blueline.DesignSystemAlias)
	}
	if d.System {
		d.Name = doc.DesignSystem().Title
	}
	for _, use := range doc.FontUses() {
		d.Fonts = append(d.Fonts, use.Family)
	}
	if d.Art = doc.Art() != nil; !d.Art {
		d.Screens = doc.ScreenCount()
		return d
	}
	for _, n := range doc.Artboards() {
		d.Artboards = append(d.Artboards, Artboard{ID: n.ID, Name: n.Name(), Width: n.NumOr("width", 0), Height: n.NumOr("height", 0)})
	}
	return d
}

// CreateProjectDesignSystem writes a new design system in the project: empty,
// or from, a system document such as a starter look, under title.
func CreateProjectDesignSystem(p Project, title string, from *ble.Document) (string, error) {
	name, err := designSystemFileName(title)
	if err != nil {
		return "", err
	}
	title = strings.TrimSpace(title)
	system := ble.NewDesignSystem(title)
	if from != nil {
		system = from.Clone()
		system.DesignSystem().Title = title
	}
	data, err := system.Bytes()
	if err != nil {
		return "", err
	}
	return WriteProjectDesign(p, name, data)
}

// designSystemFileName is the file a system called title is asked to be saved
// as.
func designSystemFileName(title string) (string, error) {
	if title = strings.TrimSpace(title); title == "" {
		return "", errors.New("design system name is required")
	}
	return title + docpath.LibraryExt, nil
}

// CreateArt writes a new art file with one empty artboard into folder, adding
// a number to name when the name is taken. system, when not "", is the design
// system file whose tokens the artwork can use.
func CreateArt(p Project, folder, name, system string) (string, error) {
	art := ble.NewArt()
	if system != "" {
		source, err := ble.ReadDesignSystem(system)
		if err != nil {
			return "", err
		}
		_, dir, err := folderDir(p, folder)
		if err != nil {
			return "", err
		}
		art.SetDir(dir)
		if err := bindSystem(art, source, system, DefaultModes(source)); err != nil {
			return "", err
		}
	}
	data, err := art.Bytes()
	if err != nil {
		return "", err
	}
	return createIn(p, folder, docpath.Title(name)+docpath.ArtExt, data)
}

// DefaultModes picks the first value of every theme axis in system.
func DefaultModes(system *ble.Document) ble.Theme {
	modes := ble.Theme{}
	for axis, values := range system.Themes {
		if len(values) > 0 {
			modes[axis] = values[0]
		}
	}
	return modes
}

// CreateNamedDesignUsingSystem writes a new design bound to the design
// system at path, starting in the given theme modes.
func CreateNamedDesignUsingSystem(p Project, name, path string, modes ble.Theme) (string, error) {
	system, err := ble.ReadDesignSystem(path)
	if err != nil {
		return "", err
	}
	root, err := p.Root()
	if err != nil {
		return "", err
	}
	doc := ble.NewDocument()
	doc.SetDir(DesignDir(root))
	if err := bindSystem(doc, system, path, modes); err != nil {
		return "", err
	}
	data, err := doc.Bytes()
	if err != nil {
		return "", err
	}
	return WriteProjectDesign(p, name, data)
}

// bindSystem attaches the design system at path, read as system, to the new
// document doc, starting in the given theme modes.
func bindSystem(doc, system *ble.Document, path string, modes ble.Theme) error {
	for axis, values := range system.Themes {
		selected := modes[axis]
		if !slices.Contains(values, selected) {
			return fmt.Errorf("choose a valid initial %s mode", axis)
		}
		if doc.Themes == nil {
			doc.Themes = map[string][]string{}
		}
		doc.Themes[axis] = []string{selected}
		for _, value := range values {
			if value != selected {
				doc.Themes[axis] = append(doc.Themes[axis], value)
			}
		}
	}
	return ble.NewWorkspace(doc).AttachDesignSystem(path)
}

// WriteProjectDesign writes data as a new .ble file in the project's design
// folder, adding a number to name when the name is taken.
func WriteProjectDesign(p Project, name string, data []byte) (string, error) {
	root, err := p.Root()
	if err != nil {
		return "", err
	}
	dir := DesignDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
		return "", fmt.Errorf("create design folder: %w", err)
	}
	return writeNewDesign(dir, name, data)
}

// writeNewDesign writes data as a new .ble file in dir, adding a number to
// name when the name is taken.
func writeNewDesign(dir, name string, data []byte) (string, error) {
	title, ext := designFileParts(name)
	for i := 1; ; i++ {
		path := filepath.Join(dir, docpath.Numbered(title, " ", i)+ext)
		err := CreateFile(path, data, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return path, nil
	}
}

// designFileParts splits the file name a design is asked to be saved as into
// its title and its extension, a design system's or a design's.
func designFileParts(name string) (title, ext string) {
	ext = docpath.DocumentExt
	name = filepath.Base(name)
	if docpath.IsLibrary(name) || docpath.IsArt(name) {
		ext = docpath.Ext(name)
		name = docpath.Title(name)
	} else {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	if name == "" || name == "." {
		name = "Untitled"
	}
	return name, ext
}

// CreateFile writes data to a new file at path. It fails with an error
// matching fs.ErrExist when path is taken, and leaves no file behind when the
// write fails.
func CreateFile(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm) //nolint:gosec // G304: callers pass a new file's path
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// NextDesignSystemPath is where CreateProjectDesignSystem would write a system
// called title.
func NextDesignSystemPath(p Project, title string) (string, error) {
	root, err := p.Root()
	if err != nil {
		return "", err
	}
	name, err := designSystemFileName(title)
	if err != nil {
		return "", err
	}
	title, ext := designFileParts(name)
	for i := 1; ; i++ {
		path := filepath.Join(DesignDir(root), docpath.Numbered(title, " ", i)+ext)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path, nil
		} else if err != nil {
			return "", fmt.Errorf("check %s: %w", path, err)
		}
	}
}

// ImportDesign copies a .pen or .ble design, with its libraries and local
// assets, into the project as .ble files. It gives each import its own dependency
// directory. References are rewritten, so collisions and ../ paths cannot
// overwrite project files.
func ImportDesign(p Project, source string) (string, error) {
	root, err := p.Root()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(DesignDir(root), 0o755); err != nil { //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
		return "", fmt.Errorf("create design folder: %w", err)
	}
	bundle, err := os.MkdirTemp(DesignDir(root), ".import-")
	if err != nil {
		return "", fmt.Errorf("stage import: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(bundle)
		}
	}()
	copied := map[string]string{}
	visiting := map[string]bool{}
	// Files a design references that do not exist: it still imports, with
	// these references unchanged, and reports them when it opens.
	missing := map[string]bool{}
	var copyFile func(string, bool) (string, error)
	copyFile = func(src string, document bool) (string, error) {
		src, err := filepath.Abs(src)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", src, err)
		}
		src, err = filepath.EvalSymlinks(src)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", src, err)
		}
		info, err := os.Stat(src)
		if err != nil {
			return "", fmt.Errorf("stat %s: %w", src, err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("import dependency is not a regular file: %s", src)
		}
		if visiting[src] {
			return "", fmt.Errorf("cyclic design import: %s", src)
		}
		if dest, ok := copied[src]; ok {
			return dest, nil
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return "", fmt.Errorf("import dependency %s: %w", src, err)
		}
		name := filepath.Base(src)
		if document {
			name = penimport.NativeName(name)
		}
		dest := filepath.Join(bundle, fmt.Sprintf("%d-%s", len(copied)+1, name))
		copied[src], visiting[src] = dest, true
		defer delete(visiting, src)
		if document {
			var value map[string]any
			decoder := json.NewDecoder(strings.NewReader(string(ble.StripJSONC(data))))
			decoder.UseNumber()
			if err := decoder.Decode(&value); err != nil {
				return "", fmt.Errorf("read design: %w", err)
			}
			if err := penimport.ToNative(value); err != nil {
				return "", fmt.Errorf("import %s: %w", filepath.Base(src), err)
			}
			reference := func(uri string, isDocument bool) (string, error) {
				if strings.Contains(uri, "://") && !strings.HasPrefix(uri, "file://") {
					return uri, nil
				}
				path := strings.TrimPrefix(uri, "file://")
				if !filepath.IsAbs(path) {
					path = filepath.Join(filepath.Dir(src), path)
				}
				if _, err := os.Stat(path); !isDocument && errors.Is(err, os.ErrNotExist) {
					missing[uri] = true
					return uri, nil
				}
				target, err := copyFile(path, isDocument)
				if err != nil {
					return "", err
				}
				rel, err := filepath.Rel(filepath.Dir(dest), target)
				return filepath.ToSlash(rel), err
			}
			if imports, ok := value["imports"].(map[string]any); ok {
				for alias, raw := range imports {
					uri, ok := raw.(string)
					if !ok {
						return "", fmt.Errorf("invalid import %s", alias)
					}
					imports[alias], err = reference(uri, true)
					if err != nil {
						return "", err
					}
				}
			}
			var refErr error
			value["children"] = rewriteFileRefs("children", value["children"], func(uri string) string {
				if refErr != nil {
					return uri
				}
				rewritten, err := reference(uri, false)
				refErr = err
				return rewritten
			})
			if refErr != nil {
				return "", refErr
			}
			data, err = json.MarshalIndent(value, "", "  ")
			if err != nil {
				return "", fmt.Errorf("encode %s: %w", filepath.Base(src), err)
			}
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil { //nolint:gosec // G703: dest is a fresh name inside the bundle this import created
			return "", fmt.Errorf("write %s: %w", dest, err)
		}
		return dest, nil
	}
	staged, err := copyFile(source, true)
	if err != nil {
		return "", err
	}
	f, err := os.Open(staged) //nolint:gosec // G304: staged is a file this import just wrote
	if err != nil {
		return "", fmt.Errorf("open %s: %w", staged, err)
	}
	doc, err := ble.Parse(f, bundle)
	_ = f.Close()
	if err != nil {
		return "", err
	}
	if len(doc.LibErrors()) > 0 {
		return "", fmt.Errorf("imported design has unavailable libraries: %v", doc.LibErrors())
	}
	// The top-level file lives one directory above its staged dependencies.
	for alias, rel := range doc.Imports {
		doc.Imports[alias] = filepath.ToSlash(filepath.Join(filepath.Base(bundle), rel))
	}
	rewriteNodeFiles(doc, func(v string) string {
		if !strings.Contains(v, "://") && !missing[v] {
			return filepath.ToSlash(filepath.Join(filepath.Base(bundle), v))
		}
		return v
	})
	var out strings.Builder
	if err := doc.Write(&out); err != nil {
		return "", err
	}
	if err := os.Remove(staged); err != nil {
		return "", fmt.Errorf("remove %s: %w", staged, err)
	}
	path, err := WriteProjectDesign(p, penimport.NativeName(filepath.Base(source)), []byte(out.String()))
	if err != nil {
		return "", err
	}
	keep = true
	// The bundle holds the design's dependencies; without any it would be
	// left behind empty.
	if len(copied) == 1 {
		if err := os.Remove(bundle); err != nil {
			slog.Warn("empty import folder left behind", "path", bundle, "error", err)
		}
	}
	return path, nil
}

// Rename saves the list with the project at index renamed. It fails when the
// index is out of range or name is blank.
func Rename(ps []Project, index int, name string) ([]Project, error) {
	if index < 0 || index >= len(ps) {
		return ps, errors.New("project no longer exists")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ps, errors.New("project name is required")
	}
	next := append([]Project(nil), ps...)
	next[index].Name = name
	if err := Save(next); err != nil {
		return ps, err
	}
	return next, nil
}

func selectedProjectPath() (string, error) {
	p, err := projectsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "selected-project"), nil
}

// LoadSelected returns the index of the last selected project, the first
// project, or -1 when there are none.
func LoadSelected(ps []Project) int {
	path, err := selectedProjectPath()
	var data []byte
	if err == nil {
		data, err = os.ReadFile(path) //nolint:gosec // G304: path is the app's own selected-project file
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("last selected project not read", "error", err)
	}
	if err == nil {
		if i := slices.IndexFunc(ps, func(p Project) bool { return p.Path == string(data) }); i >= 0 {
			return i
		}
	}
	if len(ps) > 0 {
		return 0
	}
	return -1
}

// SaveSelected remembers which project folder was last selected.
func SaveSelected(path string) error {
	p, err := selectedProjectPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return fmt.Errorf("create app data folder: %w", err)
	}
	if err := atomicfile.WriteFile(p, []byte(path), 0o600); err != nil {
		return fmt.Errorf("remember selected project: %w", err)
	}
	return nil
}

// MarkOpened records that the project at path, as the app keys it, was shown
// now. A path that is no registered project is ignored.
func MarkOpened(path string, now time.Time) error {
	ps, err := Load()
	if err != nil {
		return err
	}
	for i, p := range ps {
		if docpath.Canonical(p.Path) == docpath.Canonical(path) {
			ps[i].Opened = now
			return Save(ps)
		}
	}
	return nil
}

// DesignToOpen is the design a project opens with when none of its designs
// is open: the one it showed last, else its first design, else its first
// design system, else a new design it creates.
func DesignToOpen(p Project) (string, error) {
	designs, err := DiscoverDesigns(p)
	if err != nil {
		return "", err
	}
	var system, art string
	for _, d := range designs {
		switch {
		case d.Err != nil:
		case p.LastDesign != "" && d.RelPath() == p.LastDesign:
			return d.Path, nil
		case d.Art:
			if art == "" {
				art = d.Path
			}
		case d.System:
			if system == "" {
				system = d.Path
			}
		}
	}
	for _, d := range designs {
		if d.Err == nil && !d.System && !d.Art {
			return d.Path, nil
		}
	}
	if system != "" {
		return system, nil
	}
	if art != "" {
		return art, nil
	}
	return CreateDesignIn(p, "", "Untitled")
}

// RememberDesign records path as the last opened design of its project.
func RememberDesign(path string) error {
	ps, i, rel, err := designProject(path)
	if err != nil || i < 0 {
		return err
	}
	ps[i].LastDesign = rel
	return Save(ps)
}

// RenameRememberedDesign keeps a project's last opened design pointing at a
// design that moved from one path to another.
func RenameRememberedDesign(from, to string) error {
	ps, i, rel, err := designProject(to)
	if err != nil || i < 0 {
		return err
	}
	if was, ok := ps[i].Rel(from); !ok || was != ps[i].LastDesign {
		return nil
	}
	ps[i].LastDesign = rel
	return Save(ps)
}

// designProject loads the projects and finds the index of the one that holds
// the design at path, with the design's path inside its .blueline folder. The
// index is -1 when there is none, as for a vendored library.
func designProject(path string) ([]Project, int, string, error) {
	ps, err := Load()
	if err != nil {
		return nil, -1, "", err
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, -1, "", fmt.Errorf("resolve %s: %w", path, err)
	}
	found := ForDocument(ps, canonical)
	if found == nil {
		return ps, -1, "", nil
	}
	rel, _ := found.Rel(canonical)
	folder := ""
	for name := range strings.SplitSeq(ParentFolder(rel), "/") {
		if name != "" && reservedFolder(folder, name) {
			return ps, -1, "", nil
		}
		folder = name
	}
	i := slices.IndexFunc(ps, func(p Project) bool { return docpath.Canonical(p.Path) == found.Path })
	return ps, i, rel, nil
}
