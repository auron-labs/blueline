package implementation

// watch.go: the files statuses are computed from, and whether they changed
// since. Code files can be anywhere in the project, so they are compared by
// size and time when asked rather than watched.

import (
	"blueline/internal/ble"
	"blueline/internal/filestamp"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"path/filepath"
)

// Watcher holds the statuses of one design's links and knows when the files
// behind them change.
type Watcher struct {
	File   File
	Checks map[string]Check // by node id

	root, design string
	files        []filestamp.Stamp
}

// NewWatcher is for the design called design in links, in the project at root.
// design is "" for a file that is not a design of the project.
func NewWatcher(root, design string) Watcher { return Watcher{root: root, design: design} }

// Changed reports whether the project's file or the code of the design's links
// differs from what the last Refresh read.
func (w *Watcher) Changed() bool {
	for _, f := range w.files {
		if !f.Current() {
			return true
		}
	}
	return false
}

// Refresh reads the project's file and checks the design's links against doc.
// What could be checked is kept when something else fails.
func (w *Watcher) Refresh(doc *ble.Document) error {
	// Each file is stamped before it is read, so a change made while checking
	// is seen by the next Changed.
	w.files = []filestamp.Stamp{filestamp.Of(Path(w.root))}
	w.Checks = map[string]Check{}
	var err error
	if w.File, err = Load(w.root); err != nil {
		return err
	}
	if w.design == "" {
		return nil
	}
	links := w.File.ForDesign(w.design)
	w.files = append(w.files, codeStamps(w.root, links)...)
	if !w.File.Enabled {
		return nil
	}
	var failures []error
	for _, l := range links {
		check, err := l.Check(w.root, doc)
		if err != nil {
			failures = append(failures, fmt.Errorf("check %s in %s: %w", l.Node, l.Design, err))
			continue
		}
		w.Checks[l.Node] = check
	}
	return errors.Join(failures...)
}

// ReportSources reads the project's file and stamps the files a Report of the
// project at root is computed from. When something cannot be read, what could
// be is still returned.
func ReportSources(root string) (File, []filestamp.Stamp, error) {
	stamps := []filestamp.Stamp{filestamp.Of(Path(root))}
	file, loadErr := Load(root)
	designs, designsErr := projects.DesignFiles(root)
	for _, design := range designs {
		stamps = append(stamps, filestamp.Of(design))
	}
	return file, append(stamps, codeStamps(root, file.Links)...), errors.Join(loadErr, designsErr)
}

func codeStamps(root string, links []Link) []filestamp.Stamp {
	var stamps []filestamp.Stamp
	for _, l := range links {
		for _, c := range l.Code {
			stamps = append(stamps, filestamp.Of(filepath.Join(root, filepath.FromSlash(c.Path))))
		}
	}
	return stamps
}
