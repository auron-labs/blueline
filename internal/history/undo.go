package history

// undo.go keeps the undo history of a design on disk, inside the design's
// history folder, so that it survives closing the design and quitting the app
// and moves with the versions.
//
// A folder holds one gzipped file per undo step, named by the step's ID, and
// one index per saved state of the design, named by the SHA-256 of the bytes
// written. An index lists the steps that lead back from that state, oldest
// first. Nothing is rewritten in place, and a step file is replaced only by a
// copy that has grown: a step only gains nodes it had not touched, so every
// earlier saved state still reads it correctly.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/imagestore"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/auron-labs/mygo/framework/logging"
)

const (
	undoFormatVersion = 1
	// keepUndoIndexes is how many of the most recent saved states keep their
	// history.
	keepUndoIndexes = 20

	undoDirName     = "undo"
	undoIndexSuffix = ".index.json"
	undoStepSuffix  = ".step.gz"
)

var (
	// undoStepID is what a step ID looks like: it becomes a file name.
	undoStepID = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
	// storedImage finds the stored images a step's text refers to.
	storedImage = regexp.MustCompile(imagestore.NamePattern)
)

type undoIndex struct {
	Version int             `json:"version"`
	Steps   []undoIndexStep `json:"steps"` // oldest first
}

type undoIndexStep struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	// Images are the stored image names the step's text refers to.
	Images []string `json:"images,omitempty"`
}

// UndoStore is the undo history of one design. Store.Undo returns the same
// UndoStore for a design every time, so the app's writes and collections to it
// never overlap.
type UndoStore struct {
	// dir is where the store's files are; Store.Move changes it. Read it with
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

var undoStores sync.Map // folder -> *UndoStore

// UndoDir returns the folder holding the undo history of the document at path,
// inside the document's history folder. It is not created.
func (s *Store) UndoDir(docPath string) (string, error) {
	dir, err := s.dir(docPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, undoDirName), nil
}

// Undo returns the undo history of the document at path, whose folder is
// created when first written.
func (s *Store) Undo(docPath string) (*UndoStore, error) {
	dir, err := s.UndoDir(docPath)
	if err != nil {
		return nil, err
	}
	return openUndo(dir), nil
}

func openUndo(dir string) *UndoStore {
	u, _ := undoStores.LoadOrStore(dir, &UndoStore{dir: dir, written: map[string]writtenStep{}})
	return u.(*UndoStore)
}

// SaveUndo saves steps as the undo history of the document at path as it
// stands when its file holds text.
func (s *Store) SaveUndo(path string, text []byte, steps []ble.SavedStep) error {
	u, err := s.Undo(path)
	if err != nil {
		return err
	}
	return u.Save(contentHash(text), steps)
}

// LoadUndo returns the undo history saved for the document at path when its
// file held the content with this SHA-256, as UndoStore.Load does.
func (s *Store) LoadUndo(path string, sum [sha256.Size]byte) ([]ble.SavedStep, error) {
	u, err := s.Undo(path)
	if err != nil {
		return nil, err
	}
	return u.Load(hex.EncodeToString(sum[:]))
}

// CopyUndo gives the file at to, a copy of the document at from, the undo
// history saved for its content.
func (s *Store) CopyUndo(from, to string) error {
	data, err := os.ReadFile(to) //nolint:gosec // G304: the design file that was just saved
	if err != nil {
		return fmt.Errorf("read the copy: %w", err)
	}
	sum := sha256.Sum256(data)
	steps, err := s.LoadUndo(from, sum)
	if err != nil || len(steps) == 0 {
		return err
	}
	return s.SaveUndo(to, data, steps)
}

// moveUndo makes the undo store for the folder from the store for to, after
// the folder has been renamed. Steps loaded from it read their files from the
// new place, and what was written stays known. A store already open for to is
// dropped.
func moveUndo(from, to string) {
	v, ok := undoStores.Load(from)
	if !ok || from == to {
		return
	}
	u := v.(*UndoStore)
	u.dirMu.Lock()
	u.dir = to
	u.dirMu.Unlock()
	undoStores.Delete(from)
	undoStores.Store(to, u)
}

func (u *UndoStore) folder() string {
	u.dirMu.Lock()
	defer u.dirMu.Unlock()
	return u.dir
}

// Save writes the steps that are not on disk or have grown since, then the
// index for the saved state whose bytes hash to hash (hex SHA-256). If it
// fails, that state has no history; steps already written stay and are not
// written again.
func (u *UndoStore) Save(hash string, steps []ble.SavedStep) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if err := os.MkdirAll(u.folder(), dirPerm); err != nil {
		return fmt.Errorf("create undo history folder: %w", err)
	}
	idx := undoIndex{Version: undoFormatVersion, Steps: make([]undoIndexStep, len(steps))}
	for i, st := range steps {
		w, err := u.ensureWritten(st)
		if err != nil {
			return err
		}
		idx.Steps[i] = undoIndexStep{ID: st.ID, Label: st.Label, Key: st.Key, Images: w.images}
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return fmt.Errorf("encode undo index: %w", err)
	}
	if err := atomicfile.WriteFile(filepath.Join(u.folder(), hash+undoIndexSuffix), data, filePerm); err != nil {
		return fmt.Errorf("write undo index: %w", err)
	}
	return u.dropOldIndexes(u.folder())
}

// ensureWritten writes st unless that copy, or a newer one, is on disk. A
// capture can be written after a later one that saw the step grow, and
// replacing the larger file with it would give an earlier saved state steps
// that never existed.
func (u *UndoStore) ensureWritten(st ble.SavedStep) (writtenStep, error) {
	if w, ok := u.written[st.ID]; ok && w.rev >= st.Rev {
		return w, nil
	}
	if !st.HasContent() {
		// A step loaded and not read since: its file may already be here, as
		// when the history moved with the design.
		if text, err := readUndoStep(u.stepPath(st.ID)); err == nil {
			w := writtenStep{rev: st.Rev, images: storedImages(text)}
			u.written[st.ID] = w
			return w, nil
		}
	}
	text, err := st.Content()
	if err != nil {
		return writtenStep{}, fmt.Errorf("undo step: %w", err)
	}
	if err := writeGzip(u.stepPath(st.ID), text); err != nil {
		return writtenStep{}, fmt.Errorf("write undo step: %w", err)
	}
	w := writtenStep{rev: st.Rev, images: storedImages(text)}
	u.written[st.ID] = w
	return w, nil
}

func storedImages(text []byte) []string {
	matches := storedImage.FindAll(text, -1)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, string(m))
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (u *UndoStore) stepPath(id string) string {
	return filepath.Join(u.folder(), id+undoStepSuffix)
}

// Load returns the steps of the index for the saved state with this hash, or
// none when there is no index. A step's content is read when it is first
// applied. A step whose file is missing, and every step before it, is left
// out: the history then reaches back as far as it can be read.
func (u *UndoStore) Load(hash string) ([]ble.SavedStep, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	idx, err := readUndoIndex(filepath.Join(u.folder(), hash+undoIndexSuffix))
	if errors.Is(err, errNoUndoIndex) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	first := 0
	for i, st := range idx.Steps {
		if _, err := os.Stat(u.stepPath(st.ID)); err != nil {
			first = i + 1
		}
	}
	steps := make([]ble.SavedStep, 0, len(idx.Steps)-first)
	for _, st := range idx.Steps[first:] {
		id := st.ID
		steps = append(steps, ble.LoadStep(id, st.Label, st.Key, func() ([]byte, error) { return readUndoStep(u.stepPath(id)) }))
		if _, ok := u.written[id]; !ok {
			u.written[id] = writtenStep{images: st.Images}
		}
	}
	return steps, nil
}

func readUndoStep(path string) ([]byte, error) {
	data, err := readGzip(path)
	if err != nil {
		return nil, fmt.Errorf("read undo step %s: %w", filepath.Base(path), err)
	}
	return data, nil
}

// errNoUndoIndex is returned by readUndoIndex for an index that does not
// exist.
var errNoUndoIndex = errors.New("no such undo index")

func readUndoIndex(path string) (*undoIndex, error) {
	data, err := os.ReadFile(path) //nolint:gosec // an index in the undo history folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoUndoIndex
	}
	if err != nil {
		return nil, fmt.Errorf("read undo index: %w", err)
	}
	var idx undoIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("read undo index %s: %w", filepath.Base(path), err)
	}
	if idx.Version != undoFormatVersion {
		return nil, fmt.Errorf("read undo index %s: unsupported version %d", filepath.Base(path), idx.Version)
	}
	for _, st := range idx.Steps {
		if !undoStepID.MatchString(st.ID) {
			return nil, fmt.Errorf("read undo index %s: invalid step ID %q", filepath.Base(path), st.ID)
		}
	}
	return &idx, nil
}

// undoIndexFiles returns the paths of the indexes in dir, most recently
// written first.
func undoIndexFiles(dir string) ([]string, error) {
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
		if e.IsDir() || !strings.HasSuffix(e.Name(), undoIndexSuffix) {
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

// dropOldIndexes deletes all but the keepUndoIndexes most recent indexes. It
// leaves step files alone: see Collect.
func (u *UndoStore) dropOldIndexes(dir string) error {
	paths, err := undoIndexFiles(dir)
	if err != nil || len(paths) <= keepUndoIndexes {
		return err
	}
	var errs []error
	for _, p := range paths[keepUndoIndexes:] {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Collect deletes the indexes beyond the most recent keepUndoIndexes, then the
// step files no remaining index lists. Call it when a design opens and after
// its last write when it closes: it waits for a save in progress, and steps
// written for a state not yet indexed are never seen.
func (u *UndoStore) Collect() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	// Read once: Move can rename the folder meanwhile, and the indexes of one
	// folder must not decide which step files of another are unused.
	dir := u.folder()
	if err := u.dropOldIndexes(dir); err != nil {
		return err
	}
	paths, err := undoIndexFiles(dir)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, p := range paths {
		idx, err := readUndoIndex(p)
		if errors.Is(err, errNoUndoIndex) {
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
	files, err := filepath.Glob(filepath.Join(dir, "*"+undoStepSuffix))
	if err != nil {
		return fmt.Errorf("list undo steps: %w", err)
	}
	var errs []error
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), undoStepSuffix)
		if used[id] {
			continue
		}
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		delete(u.written, id)
	}
	return errors.Join(errs...)
}

// UndoImages returns the names of the stored images that the saved undo
// history of the document at path refers to. An index that cannot be read is
// skipped, and reported once by logging: it cannot give an undo history, so it
// keeps nothing.
func (s *Store) UndoImages(docPath string) (map[string]bool, error) {
	dir, err := s.UndoDir(docPath)
	if err != nil {
		return nil, err
	}
	return undoImages(dir)
}

func undoImages(dir string) (map[string]bool, error) {
	paths, err := undoIndexFiles(dir)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, p := range paths {
		idx, err := readUndoIndex(p)
		if errors.Is(err, errNoUndoIndex) {
			continue
		}
		if err != nil {
			if _, seen := reportedUndoIndexes.LoadOrStore(p, true); !seen {
				logging.ReportUnexpected(context.Background(), slog.Default(), "UndoImages", "history", fmt.Errorf("undo history: skipping an unreadable index: %w", err))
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

// reportedUndoIndexes holds the indexes undoImages has logged.
var reportedUndoIndexes sync.Map
