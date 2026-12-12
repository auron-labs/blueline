package editor

// command_palette_search.go: what the command palette lists for a query, and
// how its rows read. Nothing here reads the disk.

import (
	"blueline/internal/projects"
	"cmp"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type paletteScope uint8

const (
	paletteAll paletteScope = iota
	paletteProjects
	paletteFiles
	paletteScopes // the number of scopes
)

// recentFileLimit is how many files the palette lists before anything is typed.
const recentFileLimit = 4

// paletteProject is a project the palette can open.
type paletteProject struct {
	project projects.Project
	branch  string
	missing bool // the folder is not there
	bare    bool // the folder is there without a .blueline folder
	// position is its place in the sidebar, from 1; 0 while it is not there.
	position int
	current  bool // the window shows, or returns to, one of its designs
}

// paletteFile is a design or design system of a project.
type paletteFile struct {
	project  string // the project's name
	folder   string // slash-separated, inside .blueline
	name     string
	path     string
	system   bool
	modified time.Time
	unsaved  bool
	app      *editorApp // nil while the file is not open
}

type paletteRowKind uint8

const (
	paletteHeading paletteRowKind = iota
	paletteProjectRow
	paletteFileRow
)

// paletteRow is one row of the results. It is comparable, so a list makes a
// row again only when what it was built from changes.
type paletteRow struct {
	kind    paletteRowKind
	key     string // unique among the rows
	query   string // what matched, to highlight
	title   string // a heading's
	count   int    // the rows under a heading
	project paletteProject
	file    paletteFile
}

type paletteResults struct {
	rows []paletteRow
	// counts are how many projects and files each scope lists.
	counts [paletteScopes]int
}

func samePaletteResults(a, b paletteResults) bool {
	return a.counts == b.counts && slices.Equal(a.rows, b.rows)
}

// searchPalette lists what scope holds for query: before anything is typed the
// projects in the sidebar and the newest files, else the projects and files the
// query matches, best first.
func searchPalette(all []paletteProject, files []paletteFile, query string, scope paletteScope) paletteResults {
	query = strings.TrimSpace(query)
	projectTitle, fileTitle := "Projects", "Files"
	var foundProjects []paletteProject
	var foundFiles []paletteFile
	if query == "" {
		projectTitle, fileTitle = "Open projects", "Recent files"
		for _, p := range all {
			if p.position > 0 {
				foundProjects = append(foundProjects, p)
			}
		}
		slices.SortFunc(foundProjects, func(a, b paletteProject) int { return cmp.Compare(a.position, b.position) })
		foundFiles = slices.SortedFunc(slices.Values(files), newerFile)
		foundFiles = foundFiles[:min(recentFileLimit, len(foundFiles))]
	} else {
		foundProjects = matchingProjects(all, query)
		foundFiles = matchingFiles(files, query)
	}

	var results paletteResults
	results.counts = [paletteScopes]int{len(foundProjects) + len(foundFiles), len(foundProjects), len(foundFiles)}
	heading := func(title string, count int) {
		if scope == paletteAll && count > 0 {
			results.rows = append(results.rows, paletteRow{kind: paletteHeading, key: "heading:" + title, title: title, count: count})
		}
	}
	if scope != paletteFiles {
		heading(projectTitle, len(foundProjects))
		for _, p := range foundProjects {
			results.rows = append(results.rows, paletteRow{kind: paletteProjectRow, key: "project:" + p.project.Path, query: query, project: p})
		}
	}
	if scope != paletteProjects {
		heading(fileTitle, len(foundFiles))
		for _, f := range foundFiles {
			results.rows = append(results.rows, paletteRow{kind: paletteFileRow, key: "file:" + f.path, query: query, file: f})
		}
	}
	return results
}

// matchTier ranks how query matches something called name that is found in
// place: at the start of its name, inside it, or only in its place.
func matchTier(name, place, query string) (tier int, ok bool) {
	switch {
	case strings.HasPrefix(strings.ToLower(name), strings.ToLower(query)):
		return 0, true
	case matchesQuery(name, query):
		return 1, true
	case matchesQuery(place, query):
		return 2, true
	}
	return 0, false
}

// matchingProjects are the projects whose name or folder holds query, those in
// the sidebar before others that match as well, then the last opened.
func matchingProjects(all []paletteProject, query string) []paletteProject {
	tiers := map[string]int{}
	var found []paletteProject
	for _, p := range all {
		if tier, ok := matchTier(p.project.Name, displayProjectPath(p.project.Path), query); ok {
			tiers[p.project.Path] = tier
			found = append(found, p)
		}
	}
	place := func(p paletteProject) int {
		if p.position == 0 {
			return math.MaxInt
		}
		return p.position
	}
	slices.SortStableFunc(found, func(a, b paletteProject) int {
		return cmp.Or(
			cmp.Compare(tiers[a.project.Path], tiers[b.project.Path]),
			cmp.Compare(place(a), place(b)),
			b.project.Opened.Compare(a.project.Opened),
			cmp.Compare(strings.ToLower(a.project.Name), strings.ToLower(b.project.Name)))
	})
	return found
}

// matchingFiles are the files whose name, project or folder holds query, newest
// first among those that match as well.
func matchingFiles(files []paletteFile, query string) []paletteFile {
	tiers := map[string]int{}
	var found []paletteFile
	for _, f := range files {
		if tier, ok := matchTier(f.name, path.Join(f.project, f.folder), query); ok {
			tiers[f.path] = tier
			found = append(found, f)
		}
	}
	slices.SortStableFunc(found, func(a, b paletteFile) int {
		return cmp.Or(cmp.Compare(tiers[a.path], tiers[b.path]), newerFile(a, b))
	})
	return found
}

func newerFile(a, b paletteFile) int {
	return cmp.Or(
		b.modified.Compare(a.modified),
		cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)),
		cmp.Compare(a.path, b.path))
}

// paletteKeys are the keys of the rows that can be chosen, in order.
func paletteKeys(rows []paletteRow) []string {
	var keys []string
	for _, r := range rows {
		if r.kind != paletteHeading {
			keys = append(keys, r.key)
		}
	}
	return keys
}

// paletteSelection is the key of the row Enter opens: the one chosen, else
// before anything is typed the current project, else the first. It is "" when
// there are no rows.
func paletteSelection(rows []paletteRow, chosen string) string {
	keys := paletteKeys(rows)
	if slices.Contains(keys, chosen) {
		return chosen
	}
	for _, r := range rows {
		if r.kind == paletteProjectRow && r.query == "" && r.project.current {
			return r.key
		}
	}
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// splitMatch cuts text around the first place query is in it, without regard to
// case. A text without it is all before.
func splitMatch(text, query string) (before, match, after string) {
	lower := strings.ToLower(text)
	i := strings.Index(lower, strings.ToLower(query))
	if query == "" || i < 0 {
		return text, "", ""
	}
	// Lowering keeps the number of runes, not of bytes.
	runes := []rune(text)
	start := utf8.RuneCountInString(lower[:i])
	end := start + utf8.RuneCountInString(query)
	return string(runes[:start]), string(runes[start:end]), string(runes[end:])
}

// editedAgo says how long before now a file was written.
func editedAgo(t, now time.Time) string {
	elapsed := now.Sub(t)
	year, month, day := t.Date()
	yesterdayYear, yesterdayMonth, yesterdayDay := now.AddDate(0, 0, -1).Date()
	switch {
	case elapsed < time.Minute:
		return "just now"
	case elapsed < time.Hour:
		return fmt.Sprintf("%d min ago", int(elapsed.Minutes()))
	case elapsed < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(elapsed.Hours()))
	case year == yesterdayYear && month == yesterdayMonth && day == yesterdayDay:
		return "yesterday"
	case year == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}
