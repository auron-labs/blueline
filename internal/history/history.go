// Package history keeps saved versions of documents outside the documents
// themselves. Each document gets a directory under the store root holding
// an index and one gzip snapshot per distinct content.
package history

import (
	"blueline/internal/appdata"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Reason says why a version was saved.
type Reason string

const (
	// Autosaved versions are coalesced: at most one per CoalesceWindow.
	Autosaved Reason = "Autosaved"
	// BeforeAgent marks a version saved before an agent changed the document.
	BeforeAgent Reason = "Before agent changes"
	// BeforeRestore marks a version saved before a restore.
	BeforeRestore Reason = "Before restoring a version"
	// BeforeDelete marks a version saved before a delete.
	BeforeDelete Reason = "Before deleting"
)

const (
	// CoalesceWindow is the clock-aligned span within which a new autosave
	// replaces the previous one.
	CoalesceWindow = 5 * time.Minute
	keepAll        = 24 * time.Hour
	keepHourly     = 7 * 24 * time.Hour
	keepDaily      = 30 * 24 * time.Hour

	indexName    = "index.json"
	undoDirName  = "undo"
	snapshotExt  = ".ble.gz"
	tempPrefix   = ".history-"
	dirPerm      = 0o700
	filePerm     = 0o600
	snapshotGlob = "*" + snapshotExt
)

// Version is one saved snapshot of a document.
type Version struct {
	Time   time.Time `json:"time"`
	SHA256 string    `json:"sha256"`
	Size   int64     `json:"size"`
	Reason Reason    `json:"reason"`
	// Dir is the folder the document was in when the version was saved, set
	// once it has moved out of it; the relative names in the version start
	// there.
	Dir string `json:"dir,omitempty"`
}

type index struct {
	Path     string    `json:"path"`
	Versions []Version `json:"versions"` // oldest first
}

// Store keeps document versions under a root directory.
type Store struct {
	root string
	// Now is the clock; tests replace it.
	Now func() time.Time
}

// NewStore returns a Store keeping versions under root.
func NewStore(root string) *Store {
	return &Store{root: root, Now: time.Now}
}

// DefaultStore is the per-user store shared by the app and the headless
// commands.
func DefaultStore() (*Store, error) {
	dir, err := appdata.HistoryDir()
	if err != nil {
		return nil, err
	}
	return NewStore(dir), nil
}

func (s *Store) dir(docPath string) (string, error) {
	abs, err := filepath.Abs(docPath)
	if err != nil {
		return "", fmt.Errorf("resolve document path: %w", err)
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(s.root, hex.EncodeToString(sum[:16])), nil
}

// UndoDir returns the folder holding the undo history of the document at path,
// inside the document's history folder, so that it moves with the history and
// is kept as long as it. It is not created.
func (s *Store) UndoDir(docPath string) (string, error) {
	dir, err := s.dir(docPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, undoDirName), nil
}

// Record stores data as the current content of the document at path. It
// reports whether the history changed: content equal to the newest version
// is ignored, and an autosave in the same CoalesceWindow as the newest
// autosave replaces it.
func (s *Store) Record(path string, data []byte, reason Reason) (bool, error) {
	dir, err := s.dir(path)
	if err != nil {
		return false, err
	}
	idx, err := readIndex(dir)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(data)
	v := Version{Time: s.Now(), SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)), Reason: reason}
	if n := len(idx.Versions); n > 0 {
		last := idx.Versions[n-1]
		if last.SHA256 == v.SHA256 {
			// Relabel an equal autosave so a later autosave in the same
			// bucket cannot coalesce the explicitly kept version away.
			if reason == Autosaved || last.Reason != Autosaved {
				return false, nil
			}
			idx.Versions[n-1].Reason = reason
			return false, writeIndex(dir, idx)
		}
		// Coalescing by wall-clock bucket keeps the newest autosave's own
		// time without a window that slides forever during long sessions.
		if reason == Autosaved && last.Reason == Autosaved &&
			last.Time.Truncate(CoalesceWindow).Equal(v.Time.Truncate(CoalesceWindow)) {
			idx.Versions = idx.Versions[:n-1]
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false, fmt.Errorf("resolve document path: %w", err)
	}
	idx.Path = abs
	idx.Versions = prune(append(idx.Versions, v), v.Time)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return false, fmt.Errorf("create history dir: %w", err)
	}
	if err := writeSnapshot(dir, v.SHA256, data); err != nil {
		return false, err
	}
	if err := writeIndex(dir, idx); err != nil {
		return false, err
	}
	return true, removeUnreferenced(dir, idx)
}

// List returns the document's saved versions, newest first.
func (s *Store) List(path string) ([]Version, error) {
	dir, err := s.dir(path)
	if err != nil {
		return nil, err
	}
	idx, err := readIndex(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Version, len(idx.Versions))
	for i, v := range idx.Versions {
		out[len(out)-1-i] = v
	}
	return out, nil
}

func (s *Store) Read(path string, v Version) ([]byte, error) {
	dir, err := s.dir(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, v.SHA256+snapshotExt)) //nolint:gosec // G304: opens a snapshot named by its content hash inside the history dir
	if err != nil {
		return nil, fmt.Errorf("open snapshot: %w", err)
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("open snapshot gzip: %w", err)
	}
	defer func() { _ = zr.Close() }()
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	return data, nil
}

// Move carries the history of a renamed document to its new path, noting on
// each version the folder it was saved in (see Version.Dir). History
// already stored for the new path is replaced.
func (s *Store) Move(from, to string) error {
	src, err := s.dir(from)
	if err != nil {
		return err
	}
	dst, err := s.dir(to)
	if err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	idx, err := readIndex(src)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(src, undoDirName)); len(idx.Versions) == 0 && err != nil {
		return nil //nolint:nilerr // no versions and no undo dir means there is no history to move
	}
	if from, err = filepath.Abs(from); err != nil {
		return fmt.Errorf("resolve document path: %w", err)
	}
	// A folder that is gone was renamed, taking what was beside the document
	// with it, so the names still start at the document's folder.
	if _, err := os.Stat(filepath.Dir(from)); err == nil {
		for i := range idx.Versions {
			idx.Versions[i].Dir = cmp.Or(idx.Versions[i].Dir, filepath.Dir(from))
		}
	}
	if idx.Path, err = filepath.Abs(to); err != nil {
		return fmt.Errorf("resolve document path: %w", err)
	}
	if err := writeIndex(src, idx); err != nil {
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return fmt.Errorf("clear existing history: %w", err)
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move history: %w", err)
	}
	return nil
}

// prune keeps every version from the last day, the newest per hour for the
// last week and the newest per day for the last month. versions is oldest
// first.
func prune(versions []Version, now time.Time) []Version {
	type bucket struct {
		daily bool
		start time.Time
	}
	seen := map[bucket]bool{}
	var kept []Version
	for i := len(versions) - 1; i >= 0; i-- {
		v := versions[i]
		age := now.Sub(v.Time)
		var b bucket
		switch {
		case age < keepAll:
			kept = append(kept, v)
			continue
		case age < keepHourly:
			b = bucket{false, v.Time.Truncate(time.Hour)}
		case age < keepDaily:
			y, m, d := v.Time.Local().Date()
			b = bucket{true, time.Date(y, m, d, 0, 0, 0, 0, time.Local)}
		default:
			continue
		}
		if !seen[b] {
			seen[b] = true
			kept = append(kept, v)
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return kept
}

func readIndex(dir string) (index, error) {
	var idx index
	data, err := os.ReadFile(filepath.Join(dir, indexName)) //nolint:gosec // G304: reads the index inside the history dir
	if errors.Is(err, fs.ErrNotExist) {
		return idx, nil
	}
	if err != nil {
		return idx, fmt.Errorf("read history index: %w", err)
	}
	if err := json.Unmarshal(data, &idx); err != nil {
		return idx, fmt.Errorf("read history index: %w", err)
	}
	return idx, nil
}

func writeIndex(dir string, idx index) error {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return fmt.Errorf("encode history index: %w", err)
	}
	return writeFileAtomic(filepath.Join(dir, indexName), func(w io.Writer) error {
		if _, err := w.Write(data); err != nil {
			return fmt.Errorf("write history index: %w", err)
		}
		return nil
	})
}

// writeSnapshot stores data under its hash unless that content is stored.
func writeSnapshot(dir, hash string, data []byte) error {
	path := filepath.Join(dir, hash+snapshotExt)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return writeFileAtomic(path, func(w io.Writer) error {
		zw := gzip.NewWriter(w)
		if _, err := io.Copy(zw, bytes.NewReader(data)); err != nil {
			return fmt.Errorf("write snapshot: %w", err)
		}
		return zw.Close()
	})
}

func removeUnreferenced(dir string, idx index) error {
	keep := map[string]bool{}
	for _, v := range idx.Versions {
		keep[v.SHA256+snapshotExt] = true
	}
	files, err := filepath.Glob(filepath.Join(dir, snapshotGlob))
	if err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}
	var errs []error
	for _, f := range files {
		if !keep[filepath.Base(f)] {
			errs = append(errs, os.Remove(f))
		}
	}
	return errors.Join(errs...)
}

// writeFileAtomic writes path through a temporary file in the same
// directory, so a reader never sees a partial file.
func writeFileAtomic(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), tempPrefix+"*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	err = f.Chmod(filePerm)
	if err == nil {
		err = write(f)
	}
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}
