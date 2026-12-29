package editor

// navigator_tree.go: the rows of the sidebar's tree, built from what is open
// in the window and what each project's folder held when last read. Nothing
// here reads the disk.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"cmp"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type navKind uint8

const (
	navProject navKind = iota
	navSystem          // a design system
	navFolder
	navDesign
	navArt  // an art file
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
	// folder is where new designs go from this row: the folder it names, or
	// the one its design is in; "" for .blueline itself.
	folder string
	open   bool // whether a project or folder shows what it holds
	app    *editorApp
	// unseen tells that a folded folder holds a changed design the person has
	// not viewed.
	unseen bool
	// inHeader tells that the header's name stands in for the row.
	inHeader bool
}

// fileKind is the kind of row of a file that is a design system, art or a
// design.
func fileKind(system, art bool) navKind {
	switch {
	case system:
		return navSystem
	case art:
		return navArt
	}
	return navDesign
}

// navEntry is one design of a project, listed on disk or open in an editor.
type navEntry struct {
	rel  string // slash-separated, inside .blueline
	name string
	path string
	kind navKind // navSystem, navArt or navDesign
	// modified is when the file was written, zero for one not listed yet.
	modified time.Time
	app      *editorApp // nil while the design is not open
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
		a.seenPath, a.realPath = p, docpath.Canonical(p)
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

// entries are the project's designs: those listed on disk, and any open one
// the list lacks, such as one just created or deleted outside the app.
func (s *workspace) entries() []navEntry {
	entries := scanEntries(s.scan.designs)
	at := map[string]int{}
	for i, e := range entries {
		at[e.rel] = i
	}
	for _, app := range s.editors {
		rel := s.designRel(app)
		if i, ok := at[rel]; ok {
			entries[i].app = app
			continue
		}
		base := path.Base(rel)
		entries = append(entries, navEntry{
			rel: rel, name: docpath.Title(base), path: app.doc.Path(),
			kind: fileKind(docpath.IsLibrary(base), docpath.IsArt(base)), app: app,
		})
	}
	return entries
}

// scanEntries are the designs listed on disk.
func scanEntries(designs []projects.Design) []navEntry {
	entries := make([]navEntry, 0, len(designs))
	for _, d := range designs {
		entries = append(entries, navEntry{rel: d.RelPath(), name: d.Name, path: d.Path, kind: fileKind(d.System, d.Art), modified: d.Modified})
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
		parent := ensure(projects.ParentFolder(folder))
		parent.folders = append(parent.folders, folder)
		tree[folder] = &navTreeFolder{}
		return tree[folder]
	}
	for _, folder := range folders {
		ensure(folder)
	}
	for _, e := range entries {
		folder := projects.ParentFolder(e.rel)
		ensure(folder).entries = append(ensure(folder).entries, e)
		if e.kind == navSystem {
			continue
		}
		for ; folder != ""; folder = projects.ParentFolder(folder) {
			tree[folder].count++
		}
	}
	for f := range maps.Values(tree) {
		slices.SortFunc(f.folders, projects.CompareNames)
		slices.SortStableFunc(f.entries, func(a, b navEntry) int { return projects.CompareNames(a.name, b.name) })
	}
	return tree
}

// matchesQuery reports whether a design called name is what the search for
// query is after. Every name matches the empty query.
func matchesQuery(name, query string) bool {
	return strings.Contains(strings.ToLower(name), strings.ToLower(query))
}

// designRowKey names the row of the design at rel in the project at root.
func designRowKey(root, rel string) string { return "design:" + root + "\x00" + rel }

// projectRows are the rows below an open project: in each folder its design
// systems, then its folders, then its designs. A query leaves the designs it
// matches and, open, the folders they are in.
func (s *workspace) projectRows(expanded func(key string, byDefault bool) bool, query string) []navRow {
	entries := s.entries()
	tree := folderTree(s.scan.folders, entries)
	unseen := map[string]bool{} // folders holding a changed design, at any depth
	for _, e := range entries {
		if !s.unseenChange(e.path) {
			continue
		}
		for folder := projects.ParentFolder(e.rel); folder != ""; folder = projects.ParentFolder(folder) {
			unseen[folder] = true
		}
	}
	var rows []navRow
	var list func(folder string, depth int)
	list = func(folder string, depth int) {
		f := tree[folder]
		design := func(e navEntry) {
			if !matchesQuery(e.name, query) {
				return
			}
			rows = append(rows, navRow{kind: e.kind, key: designRowKey(s.key, e.rel), space: s, depth: depth, folder: folder, name: e.name, path: e.path, app: e.app})
		}
		for _, e := range f.entries {
			if e.kind == navSystem {
				design(e)
			}
		}
		for _, child := range f.folders {
			key := folderRowKey(s.key, child)
			open := query != "" || expanded(key, false)
			at := len(rows)
			rows = append(rows, navRow{kind: navFolder, key: key, space: s, depth: depth, folder: child, name: path.Base(child), count: tree[child].count, open: open, unseen: !open && unseen[child]})
			if open {
				list(child, depth+1)
			}
			if query != "" && len(rows) == at+1 {
				rows = rows[:at] // nothing in it matches
			}
		}
		for _, e := range f.entries {
			if e.kind != navSystem {
				design(e)
			}
		}
	}
	list("", 1)
	if err := s.scan.err; err != nil && query == "" {
		rows = append(rows, navRow{kind: navNote, key: "note:" + s.key, space: s, depth: 1, name: err.Error()})
	}
	return rows
}

// navigatorRows are the rows of the whole tree, in the order the projects
// opened. A project shows its designs unless folded; a folder is folded until
// opened. A query shows the designs it matches, whatever is folded, and leaves
// out the projects with none.
func navigatorRows(spaces []*workspace, expanded func(key string, byDefault bool) bool, query string) []navRow {
	var rows []navRow
	for _, s := range spaces {
		if s.key == "" {
			for _, app := range s.editors {
				if matchesQuery(s.title(), query) {
					rows = append(rows, navRow{kind: navDesign, key: fmt.Sprintf("loose:%p", app), space: s, name: s.title(), path: app.doc.Path(), app: app})
				}
			}
			continue
		}
		open := query != "" || expanded(s.key, true)
		var below []navRow
		if open {
			below = s.projectRows(expanded, query)
		}
		if query != "" && len(below) == 0 {
			continue
		}
		rows = append(rows, navRow{kind: navProject, key: s.key, space: s, name: s.name, open: open})
		if len(below) > 0 {
			rows = append(append(rows, below...), navRow{kind: navGap, key: "gap:" + s.key, space: s})
		}
	}
	return rows
}

// isDesign reports whether the row is a design, design system or art file.
func (r navRow) isDesign() bool {
	return r.kind == navDesign || r.kind == navSystem || r.kind == navArt
}

// searchCursor is the key of the result Enter opens: the one the arrows chose,
// else the design shown, else the first. It is "" when nothing matches.
func searchCursor(rows []navRow, chosen string, shown *editorApp) string {
	var first, current string
	for _, r := range rows {
		if !r.isDesign() {
			continue
		}
		if r.key == chosen {
			return chosen
		}
		if first == "" {
			first = r.key
		}
		if shown != nil && r.app == shown {
			current = r.key
		}
	}
	return cmp.Or(current, first)
}

// stepCursor is the result by places after key, staying within the results.
func stepCursor(rows []navRow, key string, by int) string {
	var keys []string
	for _, r := range rows {
		if r.isDesign() {
			keys = append(keys, r.key)
		}
	}
	return stepKey(keys, key, by)
}

// stepKey is the key by places after key, staying within keys; "" when there
// are none.
func stepKey(keys []string, key string, by int) string {
	if len(keys) == 0 {
		return ""
	}
	return keys[max(0, min(len(keys)-1, slices.Index(keys, key)+by))]
}

// arrivedRows are the folder rows to open so that the designs next has and old
// lacked, moved or created there, show.
func arrivedRows(root string, old, next projectScan) []string {
	if old.designDir == "" || old.err != nil {
		return nil // nothing to compare with
	}
	known := map[string]bool{}
	for _, d := range old.designs {
		known[d.RelPath()] = true
	}
	// A renamed folder takes its designs along; they have not arrived.
	lost := slices.ContainsFunc(old.folders, func(f string) bool { return !slices.Contains(next.folders, f) })
	var keys []string
	for _, d := range next.designs {
		if known[d.RelPath()] || lost && !slices.Contains(old.folders, d.Folder) {
			continue
		}
		for folder := d.Folder; folder != ""; folder = projects.ParentFolder(folder) {
			keys = append(keys, folderRowKey(root, folder))
		}
	}
	return keys
}

// folderChain are the rows of the project at root down to folder, the
// project's first.
func folderChain(root, folder string) []string {
	var keys []string
	for ; folder != ""; folder = projects.ParentFolder(folder) {
		keys = append(keys, folderRowKey(root, folder))
	}
	keys = append(keys, root)
	slices.Reverse(keys)
	return keys
}

// revealKeys are the rows that must be open for a's design to show.
func (s *workspace) revealKeys(a *editorApp) []string {
	if s.key == "" {
		return nil
	}
	return folderChain(s.key, projects.ParentFolder(s.designRel(a)))
}
