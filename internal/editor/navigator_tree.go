package editor

// navigator_tree.go: the rows of the sidebar's tree, built from what is open
// in the window and what each project's folder held when last read. Nothing
// here reads the disk.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"cmp"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type navKind uint8

const (
	navProject navKind = iota
	navSystem          // a design system
	navFolder
	navDesign
	navNote // why a project's designs cannot be listed
	navGap  // below an open project
)

// navRow is one row of the tree. It is comparable, so a list makes a row again
// only when what it was built from changes.
type navRow struct {
	kind  navKind
	key   string // unique among the rows
	space *workspace
	depth int
	name  string
	path  string // the file of a design or design system
	count int    // the designs in a folder, at any depth
	open  bool   // whether a project or folder shows what it holds
	app   *editorApp
	// inHeader tells that the header's name stands in for the row.
	inHeader bool
}

// navEntry is one design of a project, listed on disk or open in an editor.
type navEntry struct {
	rel    string // slash-separated, inside .blueline
	name   string
	path   string
	system bool
	app    *editorApp // nil while the design is not open
}

// navTreeFolder is what one folder of a project holds.
type navTreeFolder struct {
	folders []string
	entries []navEntry
	count   int
}

// folderRowKey names the row of a folder of the project at root.
func folderRowKey(root, folder string) string {
	return filepath.Join(projects.DesignDir(root), filepath.FromSlash(folder))
}

// parentOf is the folder holding rel, "" for .blueline itself.
func parentOf(rel string) string {
	if dir := path.Dir(rel); dir != "." {
		return dir
	}
	return ""
}

// designDir is the folder the project's designs are in, as open designs name
// it.
func (s *workspace) designDir() string {
	if s.scan.designDir != "" {
		return s.scan.designDir
	}
	return projects.DesignDir(s.key)
}

// canonicalPath is the file of the editor's design with its links resolved,
// read again only when the design moves.
func (a *editorApp) canonicalPath() string {
	if p := a.doc.Path(); p != a.seenPath {
		a.seenPath, a.realPath = p, ble.CanonicalDocumentPath(p)
	}
	return a.realPath
}

// designRel is where the editor's design is inside the project's .blueline
// folder, else its file name.
func (s *workspace) designRel(a *editorApp) string {
	file := a.canonicalPath()
	if file == "" {
		return a.doc.State().Name
	}
	rel, err := filepath.Rel(s.designDir(), file)
	if err != nil || !filepath.IsLocal(rel) {
		return filepath.Base(file)
	}
	return filepath.ToSlash(rel)
}

// designTitle is what a design's file name calls it.
func designTitle(file string) string {
	return strings.TrimSuffix(strings.TrimSuffix(file, ".ble"), ".lib")
}

// entries are the project's designs: those listed on disk, and any open one
// the list lacks, such as one just created or deleted outside the app.
func (s *workspace) entries() []navEntry {
	entries := make([]navEntry, 0, len(s.scan.designs))
	at := map[string]int{}
	for _, d := range s.scan.designs {
		at[d.RelPath()] = len(entries)
		entries = append(entries, navEntry{rel: d.RelPath(), name: d.Name, path: d.Path, system: d.System})
	}
	for _, app := range s.editors {
		rel := s.designRel(app)
		if i, ok := at[rel]; ok {
			entries[i].app = app
			continue
		}
		base := path.Base(rel)
		entries = append(entries, navEntry{
			rel: rel, name: designTitle(base), path: app.doc.Path(),
			system: strings.HasSuffix(strings.ToLower(base), ".lib.ble"), app: app,
		})
	}
	return entries
}

// folderTree arranges the designs and folders by the folder holding them.
func folderTree(folders []string, entries []navEntry) map[string]*navTreeFolder {
	tree := map[string]*navTreeFolder{"": {}}
	var ensure func(folder string) *navTreeFolder
	ensure = func(folder string) *navTreeFolder {
		if f := tree[folder]; f != nil {
			return f
		}
		parent := ensure(parentOf(folder))
		parent.folders = append(parent.folders, folder)
		tree[folder] = &navTreeFolder{}
		return tree[folder]
	}
	for _, folder := range folders {
		ensure(folder)
	}
	for _, e := range entries {
		folder := parentOf(e.rel)
		ensure(folder).entries = append(ensure(folder).entries, e)
		if e.system {
			continue
		}
		for ; folder != ""; folder = parentOf(folder) {
			tree[folder].count++
		}
	}
	for f := range maps.Values(tree) {
		slices.SortFunc(f.folders, func(a, b string) int {
			return cmp.Compare(strings.ToLower(a), strings.ToLower(b))
		})
		slices.SortStableFunc(f.entries, func(a, b navEntry) int {
			return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
		})
	}
	return tree
}

// projectRows are the rows below an open project: in each folder its design
// systems, then its folders, then its designs.
func (s *workspace) projectRows(expanded func(key string, byDefault bool) bool) []navRow {
	tree := folderTree(s.scan.folders, s.entries())
	var rows []navRow
	var list func(folder string, depth int)
	list = func(folder string, depth int) {
		f := tree[folder]
		design := func(e navEntry) {
			kind := navDesign
			if e.system {
				kind = navSystem
			}
			rows = append(rows, navRow{kind: kind, key: "design:" + s.key + "\x00" + e.rel, space: s, depth: depth, name: e.name, path: e.path, app: e.app})
		}
		for _, e := range f.entries {
			if e.system {
				design(e)
			}
		}
		for _, child := range f.folders {
			key := folderRowKey(s.key, child)
			open := expanded(key, false)
			rows = append(rows, navRow{kind: navFolder, key: key, space: s, depth: depth, name: path.Base(child), count: tree[child].count, open: open})
			if open {
				list(child, depth+1)
			}
		}
		for _, e := range f.entries {
			if !e.system {
				design(e)
			}
		}
	}
	list("", 1)
	if err := s.scan.err; err != nil {
		rows = append(rows, navRow{kind: navNote, key: "note:" + s.key, space: s, depth: 1, name: err.Error()})
	}
	return rows
}

// navigatorRows are the rows of the whole tree, in the order the projects
// opened. A project shows its designs unless folded; a folder is folded until
// opened.
func navigatorRows(spaces []*workspace, expanded func(key string, byDefault bool) bool) []navRow {
	var rows []navRow
	for _, s := range spaces {
		if s.key == "" {
			for _, app := range s.editors {
				rows = append(rows, navRow{kind: navDesign, key: fmt.Sprintf("loose:%p", app), space: s, name: s.title(), path: app.doc.Path(), app: app})
			}
			continue
		}
		open := expanded(s.key, true)
		rows = append(rows, navRow{kind: navProject, key: s.key, space: s, name: s.name, open: open})
		if !open {
			continue
		}
		if below := s.projectRows(expanded); len(below) > 0 {
			rows = append(append(rows, below...), navRow{kind: navGap, key: "gap:" + s.key, space: s})
		}
	}
	return rows
}

// revealKeys are the rows that must be open for a's design to show.
func (s *workspace) revealKeys(a *editorApp) []string {
	if s.key == "" {
		return nil
	}
	keys := []string{s.key}
	for folder := parentOf(s.designRel(a)); folder != ""; folder = parentOf(folder) {
		keys = append(keys, folderRowKey(s.key, folder))
	}
	return keys
}
