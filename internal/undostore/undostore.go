// Package undostore keeps the undo history of a design on disk, so that it
// survives closing the design and quitting the app.
//
// A folder holds one gzipped file per undo step, named by the step's ID, and
// one index per saved state of the design, named by the SHA-256 of the bytes
// written. An index lists the steps that lead back from that state, oldest
// first. Nothing is rewritten in place, and a step file is replaced only by a
// copy that has grown: a step only gains nodes it had not touched, so every
// earlier saved state still reads it correctly.
package undostore

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/auron-labs/mygo-framework/v2/logging"
)

const (
	formatVersion = 1
	// KeepIndexes is how many of the most recent saved states keep their
	// history.
	KeepIndexes = 20

	indexSuffix = ".index.json"
	stepSuffix  = ".step.gz"
	dirPerm     = 0o700
	filePerm    = 0o600
)

var (
	// stepID is what a step ID looks like: it becomes a file name.
	stepID = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
	// imageName finds the stored images (see session.PruneImages) a step's
	// text refers to.
	imageName = regexp.MustCompile(`[0-9a-f]{64}\.(?:png|jpg|gif|webp|bmp)`)
)

type index struct {
	Version int         `json:"version"`
	Steps   []indexStep `json:"steps"` // oldest first
}

type indexStep struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	// Images are the stored image names the step's text refers to.
	Images []string `json:"images,omitempty"`
}

// Store is the undo history in one folder. Open returns the same Store for a
// folder every time, so the app's writes and collections to it never overlap.
type Store struct {
	// dir is where the store's files are; Move changes it. Read it with
	// folder, and never while holding mu: readers of a step must not wait for
	// a save.
	dirMu sync.Mutex
	dir   string
	// mu is held for all of a save, so that collect never sees step files
	// written for an index that does not exist yet.
	mu sync.Mutex
	// written holds the steps known to be on disk, as they were written or
	// loaded, with the images each refers to.
	written map[string]writtenStep
}

type writtenStep struct {
	rev    int
	images []string
}

var stores sync.Map // folder -> *Store

// Open returns the store for dir, which is created when first written.
func Open(dir string) *Store {
	s, _ := stores.LoadOrStore(dir, &Store{dir: dir, written: map[string]writtenStep{}})
	return s.(*Store)
}

// Move makes the store for the folder from the store for to, after the folder
// has been renamed. Steps loaded from it read their files from the new place,
// and what was written stays known. A store already open for to is dropped.
func Move(from, to string) {
	v, ok := stores.Load(from)
	if !ok || from == to {
		return
	}
	s := v.(*Store)
	s.dirMu.Lock()
	s.dir = to
	s.dirMu.Unlock()
	stores.Delete(from)
	stores.Store(to, s)
}

func (s *Store) folder() string {
	s.dirMu.Lock()
	defer s.dirMu.Unlock()
	return s.dir
}

// Save writes the steps that are not on disk or have grown since, then the
// index for the saved state whose bytes hash to hash (hex SHA-256). If it
// fails, that state has no history; steps already written stay and are not
// written again.
func (s *Store) Save(hash string, steps []ble.SavedStep) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.folder(), dirPerm); err != nil {
		return fmt.Errorf("create undo history folder: %w", err)
	}
	idx := index{Version: formatVersion, Steps: make([]indexStep, len(steps))}
	for i, st := range steps {
		w, err := s.ensureWritten(st)
		if err != nil {
			return err
		}
		idx.Steps[i] = indexStep{ID: st.ID, Label: st.Label, Key: st.Key, Images: w.images}
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return fmt.Errorf("encode undo index: %w", err)
	}
	if err := appdata.WriteFileAtomic(filepath.Join(s.folder(), hash+indexSuffix), data, filePerm); err != nil {
		return fmt.Errorf("write undo index: %w", err)
	}
	return s.dropOldIndexes(s.folder())
}

// ensureWritten writes st unless that copy, or a newer one, is on disk. A
// capture can be written after a later one that saw the step grow, and
// replacing the larger file with it would give an earlier saved state steps
// that never existed.
func (s *Store) ensureWritten(st ble.SavedStep) (writtenStep, error) {
	if w, ok := s.written[st.ID]; ok && w.rev >= st.Rev {
		return w, nil
	}
	if !st.HasContent() {
		// A step loaded and not read since: its file may already be here, as
		// when the history moved with the design.
		if text, err := readStep(s.stepPath(st.ID)); err == nil {
			w := writtenStep{rev: st.Rev, images: imageNames(text)}
			s.written[st.ID] = w
			return w, nil
		}
	}
	text, err := st.Content()
	if err != nil {
		return writtenStep{}, fmt.Errorf("undo step: %w", err)
	}
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	if _, err := zw.Write(text); err != nil {
		return writtenStep{}, fmt.Errorf("compress undo step: %w", err)
	}
	if err := zw.Close(); err != nil {
		return writtenStep{}, fmt.Errorf("compress undo step: %w", err)
	}
	if err := appdata.WriteFileAtomic(s.stepPath(st.ID), zipped.Bytes(), filePerm); err != nil {
		return writtenStep{}, fmt.Errorf("write undo step: %w", err)
	}
	w := writtenStep{rev: st.Rev, images: imageNames(text)}
	s.written[st.ID] = w
	return w, nil
}

func imageNames(text []byte) []string {
	var names []string
	for _, m := range imageName.FindAll(text, -1) {
		if !slices.Contains(names, string(m)) {
			names = append(names, string(m))
		}
	}
	slices.Sort(names)
	return names
}

func (s *Store) stepPath(id string) string { return filepath.Join(s.folder(), id+stepSuffix) }

// Load returns the steps of the index for the saved state with this hash, or
// none when there is no index. A step's content is read when it is first
// applied. A step whose file is missing, and every step before it, is left
// out: the history then reaches back as far as it can be read.
func (s *Store) Load(hash string) ([]ble.SavedStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := readIndex(filepath.Join(s.folder(), hash+indexSuffix))
	if errors.Is(err, errNoIndex) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	first := 0
	for i, st := range idx.Steps {
		if _, err := os.Stat(s.stepPath(st.ID)); err != nil {
			first = i + 1
		}
	}
	steps := make([]ble.SavedStep, 0, len(idx.Steps)-first)
	for _, st := range idx.Steps[first:] {
		id := st.ID
		steps = append(steps, ble.LoadStep(id, st.Label, st.Key, func() ([]byte, error) { return readStep(s.stepPath(id)) }))
		if _, ok := s.written[id]; !ok {
			s.written[id] = writtenStep{images: st.Images}
		}
	}
	return steps, nil
}

func readStep(path string) ([]byte, error) {
	zipped, err := os.ReadFile(path) //nolint:gosec // a step file in the undo history folder
	if err != nil {
		return nil, fmt.Errorf("read undo step: %w", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return nil, fmt.Errorf("read undo step %s: %w", filepath.Base(path), err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read undo step %s: %w", filepath.Base(path), err)
	}
	return data, nil
}

// errNoIndex is returned by readIndex for an index that does not exist.
var errNoIndex = errors.New("no such undo index")

func readIndex(path string) (*index, error) {
	data, err := os.ReadFile(path) //nolint:gosec // an index in the undo history folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoIndex
	}
	if err != nil {
		return nil, fmt.Errorf("read undo index: %w", err)
	}
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("read undo index %s: %w", filepath.Base(path), err)
	}
	if idx.Version != formatVersion {
		return nil, fmt.Errorf("read undo index %s: unsupported version %d", filepath.Base(path), idx.Version)
	}
	for _, st := range idx.Steps {
		if !stepID.MatchString(st.ID) {
			return nil, fmt.Errorf("read undo index %s: invalid step ID %q", filepath.Base(path), st.ID)
		}
	}
	return &idx, nil
}

// indexFiles returns the paths of the indexes in dir, most recently written
// first.
func indexFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list undo history: %w", err)
	}
	type file struct {
		path string
		mod  int64
	}
	var files []file
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), indexSuffix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed meanwhile
		}
		files = append(files, file{filepath.Join(dir, e.Name()), info.ModTime().UnixNano()})
	}
	slices.SortFunc(files, func(a, b file) int {
		return cmp.Or(cmp.Compare(b.mod, a.mod), cmp.Compare(b.path, a.path))
	})
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.path
	}
	return paths, nil
}

// dropOldIndexes deletes all but the KeepIndexes most recent indexes. It
// leaves step files alone: see Collect.
func (s *Store) dropOldIndexes(dir string) error {
	paths, err := indexFiles(dir)
	if err != nil || len(paths) <= KeepIndexes {
		return err
	}
	var errs []error
	for _, p := range paths[KeepIndexes:] {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Collect deletes the indexes beyond the most recent KeepIndexes, then the
// step files no remaining index lists. Call it when a design opens and after
// its last write when it closes: it waits for a save in progress, and steps
// written for a state not yet indexed are never seen.
func (s *Store) Collect() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Read once: Move can rename the folder meanwhile, and the indexes of one
	// folder must not decide which step files of another are unused.
	dir := s.folder()
	if err := s.dropOldIndexes(dir); err != nil {
		return err
	}
	paths, err := indexFiles(dir)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, p := range paths {
		idx, err := readIndex(p)
		if errors.Is(err, errNoIndex) {
			continue // dropped meanwhile
		}
		if err != nil {
			// What it lists is unknown, so nothing can be deleted safely.
			return err
		}
		for _, st := range idx.Steps {
			used[st.ID] = true
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"+stepSuffix))
	if err != nil {
		return fmt.Errorf("list undo steps: %w", err)
	}
	var errs []error
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), stepSuffix)
		if used[id] {
			continue
		}
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		delete(s.written, id)
	}
	return errors.Join(errs...)
}

// Images returns the names of the stored images that the steps of the indexes
// in dir refer to. An index that cannot be read is skipped, and reported once
// by logging: it cannot give an undo history, so it keeps nothing.
func Images(dir string) (map[string]bool, error) {
	paths, err := indexFiles(dir)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, p := range paths {
		idx, err := readIndex(p)
		if errors.Is(err, errNoIndex) {
			continue
		}
		if err != nil {
			if _, seen := reported.LoadOrStore(p, true); !seen {
				logging.ReportUnexpected(context.Background(), slog.Default(), "Images", "undostore", fmt.Errorf("undo history: skipping an unreadable index: %w", err))
			}
			continue
		}
		for _, st := range idx.Steps {
			for _, n := range st.Images {
				names[n] = true
			}
		}
	}
	return names, nil
}

// reported holds the indexes Images has logged.
var reported sync.Map
