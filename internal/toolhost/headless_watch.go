package toolhost

// headless_watch.go: keeps a headless host's open designs in step with their
// files, which other processes (the app, another CLI, git) may replace.

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/filestamp"
	"blueline/internal/session"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/fsnotify/fsnotify"
)

// diskSync is the host's view of its open designs' files.
type diskSync struct {
	mu      sync.Mutex // guards changed, which the watcher goroutine also writes
	changed map[string]bool

	// The rest belongs to the host's calls; the watcher goroutine never touches it.
	watcher *fsnotify.Watcher
	started bool
	dirs    map[string]bool
	sums    map[*session.Session][sha256.Size]byte // the file bytes last loaded or written
	stamps  map[string]filestamp.Stamp             // design path → its file when last looked at, for folders not watched
	notes   map[string]diskNote                    // design path → why calls on it fail
}

// diskNote fails the calls on a design. A discard is reported once; an
// unreadable file until it can be reloaded.
type diskNote struct {
	err  error
	once bool
}

func newDiskSync() diskSync {
	return diskSync{sums: map[*session.Session][sha256.Size]byte{}, stamps: map[string]filestamp.Stamp{}, notes: map[string]diskNote{}}
}

// markChanged is the only thing the watcher goroutine does with host state:
// Host.Call runs without a lock, so it must not touch sessions.
func (d *diskSync) markChanged(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.changed == nil {
		d.changed = map[string]bool{}
	}
	d.changed[path] = true
}

func (d *diskSync) takeChanged() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	paths := make([]string, 0, len(d.changed))
	for p := range d.changed {
		paths = append(paths, p)
	}
	clear(d.changed)
	return paths
}

func (d *diskSync) listen() {
	for {
		select {
		case ev, ok := <-d.watcher.Events:
			if !ok {
				return
			}
			if docpath.IsDocument(ev.Name) {
				d.markChanged(docpath.Canonical(ev.Name))
			}
		case err, ok := <-d.watcher.Errors:
			if !ok {
				return
			}
			logging.ReportUnexpected(context.Background(), slog.Default(), "diskSync.listen", "toolhost", fmt.Errorf("watch designs: %w", err))
		}
	}
}

// watch starts watching the folder of the design at path. The folder rather
// than the file, because saves replace the file by rename.
func (h *Host) watch(path string) {
	d := &h.disk
	if !d.started {
		d.started = true
		w, err := fsnotify.NewWatcher()
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "Host.watch", "toolhost", fmt.Errorf("watch designs: %w; open designs are checked for changes made elsewhere at each call instead", err))
			return
		}
		d.watcher = w
		go d.listen()
	}
	dir := filepath.Dir(path)
	if d.watcher == nil || d.dirs[dir] {
		return
	}
	if err := d.watcher.Add(dir); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "Host.watch", "toolhost", fmt.Errorf("watch designs: %s: %w", dir, err))
		return
	}
	if d.dirs == nil {
		d.dirs = map[string]bool{}
	}
	d.dirs[dir] = true
}

// StopWatching ends the host's watching of design files.
func (h *Host) StopWatching() {
	if h.disk.watcher != nil {
		_ = h.disk.watcher.Close()
	}
}

func sumOf(data []byte) [sha256.Size]byte { return sha256.Sum256(data) }

// loadDesignFile reads the design file at path along with its checksum.
func loadDesignFile(path string) (*ble.Document, [sha256.Size]byte, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, [sha256.Size]byte{}, fmt.Errorf("read design: %w", err)
	}
	d, err := designfile.Parse(data, path)
	return d, sumOf(data), err
}

// syncWithDisk reloads the open designs whose files another writer changed.
// It runs at the start of every call of a headless host.
func (h *Host) syncWithDisk() {
	if !h.headless() {
		return
	}
	d := &h.disk
	h.markUnwatched()
	for _, path := range d.takeChanged() {
		key := h.sessionKey(path)
		if key == "" {
			continue
		}
		if err := h.reloadIfChanged(key); err != nil {
			d.notes[key] = diskNote{err: fmt.Errorf("%s changed on disk but could not be reloaded: %w", key, err)}
			d.markChanged(path) // retried by the next call
		}
	}
}

// markUnwatched marks the open designs in folders that could not be watched,
// as when the system has no watches left to give, whose file is not as it was
// at the last call. A design the host neither loaded nor wrote is left alone:
// there is nothing to tell a change of its file by.
func (h *Host) markUnwatched() {
	d := &h.disk
	for key, s := range h.sessions {
		if _, known := d.sums[s]; !known || d.dirs[filepath.Dir(key)] {
			continue
		}
		if stamp := filestamp.Of(key); stamp != d.stamps[key] {
			d.stamps[key] = stamp
			d.markChanged(key)
		}
	}
}

func (h *Host) reloadIfChanged(key string) error {
	old := h.sessions[key]
	doc, sum, err := loadDesignFile(key)
	if errors.Is(err, os.ErrNotExist) {
		return nil // a later save recreates it
	}
	if err != nil {
		return err
	}
	d := &h.disk
	// The host's own saves also raise events; a file holding what this host
	// last loaded or wrote is not a change.
	if sum == d.sums[old] {
		delete(d.notes, key)
		return nil
	}
	s := session.New(doc)
	s.Save = h.saveToFile(key, s)
	h.UnregisterSession(key, old)
	delete(d.sums, old)
	h.RegisterSession("", key, s)
	d.sums[s] = sum
	h.RefreshSystemConsumers(key, s)
	for _, turn := range h.turns {
		if change := turn.changed[old]; change != nil {
			delete(turn.changed, old)
			turn.changed[s] = change
		}
	}
	if old.WS.Dirty {
		d.notes[key] = diskNote{once: true, err: fmt.Errorf("%s changed on disk, so it was reloaded and the unsaved edits made here were discarded; nothing in this call was run. Re-apply your edits to the current version.", key)} //nolint:revive,staticcheck // shown as is to the agent
	} else {
		delete(d.notes, key)
	}
	return nil
}

// diskError is why a call on the design at key must fail now, if it must.
func (h *Host) diskError(key string) error {
	note, ok := h.disk.notes[key]
	if ok && note.once {
		delete(h.disk.notes, key)
	}
	return note.err
}
