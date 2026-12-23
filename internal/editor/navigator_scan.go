package editor

// navigator_scan.go: reading the sidebar's projects off the main thread.

import (
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"blueline/internal/projects"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"reflect"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

// projectScan is what a project's folder held when it was read.
type projectScan struct {
	designDir string // the .blueline folder, links resolved
	designs   []projects.Design
	folders   []string
	branch    string // "" outside a git repository
	missing   bool   // the project's folder is not there
	err       error  // why the designs could not be listed
	branchErr error
}

func scanProject(root string) projectScan {
	info, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()):
		return projectScan{missing: true}
	case err != nil:
		return projectScan{err: fmt.Errorf("project folder: %w", err)}
	}
	scan := projectScan{designDir: docpath.Canonical(projects.DesignDir(root))}
	p := projects.Project{Path: root}
	designs, designsErr := projects.DiscoverDesigns(p)
	folders, foldersErr := projects.DiscoverFolders(p)
	branch, branchErr := gitrepo.Branch(root)
	scan.designs, scan.folders, scan.branch = designs, folders, branch
	scan.err, scan.branchErr = errors.Join(designsErr, foldersErr), branchErr
	return scan
}

const scanInterval = 2 * time.Second

// watch keeps s.scan current until unwatch, telling the views in win when it
// changes.
func (s *workspace) watch(win *mygo.Window) {
	s.stop, s.rescan = make(chan struct{}), make(chan struct{}, 1)
	go watchProject(s.key, s.stop, s.rescan, func(scan projectScan) {
		update(win, func() { s.publish(scan) })
	})
}

// publish takes a new reading of the project, unfolding the folders designs
// have arrived in.
func (s *workspace) publish(scan projectScan) {
	var folded []string
	for _, key := range arrivedRows(s.key, s.scan, scan) {
		if !rowExpanded(key, false) {
			folded = append(folded, key)
		}
	}
	if len(folded) > 0 {
		setRowsExpanded(true, folded...)
	}
	s.scan = scan
}

func (s *workspace) unwatch() {
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
}

// rescanNow reads the project again without waiting for the next tick, as
// after the app changes its files.
func (s *workspace) rescanNow() {
	select {
	case s.rescan <- struct{}{}:
	default:
	}
}

func watchProject(root string, stop, rescan <-chan struct{}, publish func(projectScan)) {
	defer errorreport.RecoverAndRepanicWithTags("watchProject", "editor")
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	var last *projectScan
	for {
		scan := scanProject(root)
		if last == nil || !reflect.DeepEqual(*last, scan) {
			if err := errors.Join(scan.err, scan.branchErr); err != nil {
				logging.ReportUnexpected(context.Background(), slog.Default(), "watchProject", "editor", fmt.Errorf("read project %s: %w", root, err))
			}
			last = &scan
			publish(scan)
		}
		select {
		case <-stop:
			return
		case <-rescan:
		case <-ticker.C:
		}
	}
}
