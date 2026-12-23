package projects

// watch.go: telling the app's views that a project changed on disk, so they
// read it again.

import (
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/fsnotify/fsnotify"
)

const (
	// pollInterval is how often a project that cannot be watched is read again.
	pollInterval = 2 * time.Second
	// settleDelay gathers the events of one change, such as a save or a
	// checkout, into one signal.
	settleDelay = 150 * time.Millisecond
)

// Watch signals on C when the project list, or the project it was made for,
// may have changed: its designs, folders and checked-out branch, and its folder
// appearing or going. Where the folders cannot be watched, as in the browser,
// it signals every two seconds instead. A signal says only to read again.
type Watch struct {
	C      <-chan struct{}
	signal chan struct{}
	folder *folderWatch
}

// Polling reports whether C is signalling on a timer rather than on changes.
func (w *Watch) Polling() bool { return w.folder.polling.Load() }

// folderWatch is the watching of one project, shared by its Watches.
type folderWatch struct {
	root    string
	start   sync.Once
	stop    chan struct{}
	polling atomic.Bool
	watches map[*Watch]bool // guarded by folderWatchesMu

	// After start, only the run goroutine touches these.
	events *fsnotify.Watcher   // nil when the system cannot watch
	names  map[string][]string // by watched folder, the entries that matter; nil means all
	logged bool                // a failure to watch has been logged
}

var (
	folderWatchesMu sync.Mutex
	folderWatches   = map[string]*folderWatch{}
)

// NewWatch watches the project at root, or only the project list when root is
// "". The folders are watched by the time it returns, so reading them after
// misses nothing.
func NewWatch(root string) *Watch {
	if root != "" {
		root = docpath.Canonical(root)
	}
	signal := make(chan struct{}, 1)
	folderWatchesMu.Lock()
	f := folderWatches[root]
	if f == nil {
		f = &folderWatch{root: root, stop: make(chan struct{}), watches: map[*Watch]bool{}}
		folderWatches[root] = f
	}
	w := &Watch{C: signal, signal: signal, folder: f}
	f.watches[w] = true
	folderWatchesMu.Unlock()
	f.start.Do(f.open)
	return w
}

// Close ends the Watch. It does not wait, so the UI thread may call it.
func (w *Watch) Close() {
	folderWatchesMu.Lock()
	defer folderWatchesMu.Unlock()
	f := w.folder
	if !f.watches[w] {
		return
	}
	delete(f.watches, w)
	if len(f.watches) == 0 {
		delete(folderWatches, f.root)
		close(f.stop)
	}
}

func (f *folderWatch) open() {
	// Windows refuses to rename a folder while one inside it is watched, which
	// would break renaming and moving design folders.
	if runtime.GOOS != "windows" {
		events, err := fsnotify.NewWatcher()
		switch {
		case err == nil:
			f.events = events
		case runtime.GOOS != "js": // the browser build has no file events
			f.report(err)
		}
	}
	f.sync()
	go f.run()
}

func (f *folderWatch) run() {
	defer errorreport.RecoverAndRepanicWithTags("folderWatch.run", "projects")
	var events <-chan fsnotify.Event
	var failures <-chan error
	if f.events != nil {
		events, failures = f.events.Events, f.events.Errors
		defer func() { _ = f.events.Close() }()
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var settled <-chan time.Time
	for {
		select {
		case <-f.stop:
			return
		case ev := <-events:
			f.forget(ev)
			if f.matters(ev.Name) && settled == nil {
				settled = time.After(settleDelay)
			}
		case err := <-failures:
			// Events may have been lost, so read again.
			logging.ReportUnexpected(context.Background(), slog.Default(), "folderWatch.run", "projects", fmt.Errorf("watch project %q: %w", f.root, err))
			if settled == nil {
				settled = time.After(settleDelay)
			}
		case <-settled:
			settled = nil
			// Folders first: what a new one already holds is read after this
			// signal, and what arrives later raises an event.
			f.sync()
			f.publish()
		case <-ticker.C:
			if f.polling.Load() {
				f.sync()
				f.publish()
			}
		}
	}
}

func (f *folderWatch) publish() {
	folderWatchesMu.Lock()
	defer folderWatchesMu.Unlock()
	for w := range f.watches {
		select {
		case w.signal <- struct{}{}:
		default:
		}
	}
}

func (f *folderWatch) matters(path string) bool {
	if _, watched := f.names[path]; watched {
		return true
	}
	names, watched := f.names[filepath.Dir(path)]
	return watched && (names == nil || slices.Contains(names, filepath.Base(path)))
}

// forget stops watching a folder that has moved or gone, and those inside it:
// a watch follows the folder, not its path.
func (f *folderWatch) forget(ev fsnotify.Event) {
	if !ev.Has(fsnotify.Remove) && !ev.Has(fsnotify.Rename) {
		return
	}
	for _, dir := range f.events.WatchList() {
		if dir == ev.Name || strings.HasPrefix(dir, ev.Name+string(filepath.Separator)) {
			_ = f.events.Remove(dir) // it may be gone already
		}
	}
}

// sync watches the folders there are now. It falls back to polling while any
// of them cannot be watched.
func (f *folderWatch) sync() {
	if f.events == nil {
		f.polling.Store(true)
		return
	}
	names, err := f.targets()
	f.names = names
	watched := f.events.WatchList()
	for _, dir := range watched {
		if _, ok := names[dir]; !ok {
			_ = f.events.Remove(dir) // it may be gone already
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(names)) {
		if slices.Contains(watched, dir) {
			continue
		}
		// A folder that has gone, or that may not be read, is left out: the
		// folder holding it raises an event when that changes.
		if addErr := f.events.Add(dir); addErr != nil && !errors.Is(addErr, fs.ErrNotExist) && !errors.Is(addErr, fs.ErrPermission) {
			err = errors.Join(err, fmt.Errorf("%s: %w", dir, addErr))
		}
	}
	f.polling.Store(err != nil)
	// A missing project folder is an ordinary state, polled until it is back.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.report(err)
	}
}

func (f *folderWatch) report(err error) {
	if f.logged {
		return
	}
	f.logged = true
	logging.ReportUnexpected(context.Background(), slog.Default(), "folderWatch", "projects", fmt.Errorf("watch project %q, reading it on a timer instead: %w", f.root, err))
}

// targets are the folders to watch: the project list's, and for a project its
// folder, its design folders and the git folder naming its branch.
func (f *folderWatch) targets() (map[string][]string, error) {
	registry, err := projectsPath()
	if err != nil {
		return nil, err
	}
	// Before the first project there may be no folder yet to hold the list.
	if _, err := os.Stat(filepath.Dir(registry)); err != nil {
		return nil, fmt.Errorf("app folder: %w", err)
	}
	names := map[string][]string{filepath.Dir(registry): {filepath.Base(registry)}}
	if f.root == "" {
		return names, nil
	}
	if _, err := os.Stat(f.root); err != nil {
		return names, fmt.Errorf("project folder: %w", err)
	}
	names[f.root] = []string{docpath.DesignDirName, ".git"}
	// A repository that cannot be read is reported by the scan of the project.
	if repo, ok, err := gitrepo.Find(f.root); err == nil && ok {
		head := repo.HeadPath()
		names[filepath.Dir(head)] = []string{filepath.Base(head)}
	}
	design, err := filepath.EvalSymlinks(DesignDir(f.root))
	if errors.Is(err, fs.ErrNotExist) {
		return names, nil
	}
	if err != nil {
		return names, fmt.Errorf("design folder: %w", err)
	}
	names[design] = nil
	err = walkDesignFolder(f.root, func(rel string, entry fs.DirEntry) {
		if entry.IsDir() {
			names[filepath.Join(design, filepath.FromSlash(rel))] = nil
		}
	})
	return names, err
}
