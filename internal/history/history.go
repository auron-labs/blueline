// Package history keeps the saved versions and the undo history of documents
// outside the documents themselves. Each document gets a directory under the
// store root holding an index and one gzip snapshot per distinct content, and
// an undo folder (see undo.go).
package history

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/projects"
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
	"slices"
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
	snapshotExt  = ".ble.gz"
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
	return filepath.Join(s.root, appdata.PathKey(abs)), nil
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
	v := Version{Time: s.Now(), SHA256: contentHash(data), Size: int64(len(data)), Reason: reason}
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
	slices.Reverse(idx.Versions)
	return idx.Versions, nil
}

func (s *Store) Read(path string, v Version) ([]byte, error) {
	dir, err := s.dir(path)
	if err != nil {
		return nil, err
	}
	data, err := readGzip(filepath.Join(dir, v.SHA256+snapshotExt))
	if err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	return data, nil
}

// EarlierVersion returns the newest saved version of the document at path
// whose content differs from current, with Dir set so that it can still be
// read after the document moves.
func (s *Store) EarlierVersion(path string, current []byte) (Version, bool, error) {
	versions, err := s.List(path)
	if err != nil {
		return Version{}, false, err
	}
	sum := contentHash(current)
	for _, v := range versions {
		if v.SHA256 == sum {
			continue
		}
		v.Dir = cmp.Or(v.Dir, filepath.Dir(path))
		return v, true, nil
	}
	return Version{}, false, nil
}

// Rebased returns the content of a version of the document now at path, naming
// its files from there.
func (s *Store) Rebased(path string, v Version) ([]byte, error) {
	data, err := s.Read(path, v)
	if err != nil || v.Dir == "" {
		return data, err
	}
	return projects.RebaseDesign(data, v.Dir, filepath.Dir(path))
}

// SavedAsCopy reports whether a document that now has another path than from
// was saved as a copy: the file at from is still there.
func SavedAsCopy(from string) bool {
	if from == "" {
		return false
	}
	_, err := os.Stat(from)
	return err == nil
}

// Follow moves the history when the document at from has been renamed to to.
// The original of a copy keeps its history, and a document that had no path
// has none.
func (s *Store) Follow(from, to string) error {
	if from == "" || SavedAsCopy(from) {
		return nil
	}
	return s.Move(from, to)
}

// Move carries the history of a renamed document to its new path, noting on
// each version the folder it was saved in (see Version.Dir). History
// already stored for the new path is replaced. Undo histories already open
// read from the new place.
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
	if err := moveFolder(src, dst, from, to); err != nil {
		return err
	}
	moveUndo(filepath.Join(src, undoDirName), filepath.Join(dst, undoDirName))
	return nil
}

func moveFolder(src, dst, from, to string) error {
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

// contentHash names a document's content, in version records and in the file
// names of snapshots and undo indexes.
func contentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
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
	for _, v := range slices.Backward(versions) {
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
	slices.Reverse(kept)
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
	if err := atomicfile.WriteJSON(filepath.Join(dir, indexName), idx, filePerm); err != nil {
		return fmt.Errorf("write history index: %w", err)
	}
	return nil
}

// writeSnapshot stores data under its hash unless that content is stored.
func writeSnapshot(dir, hash string, data []byte) error {
	path := filepath.Join(dir, hash+snapshotExt)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := writeGzip(path, data); err != nil {
		return fmt.Errorf("write snapshot: %w", err)
	}
	return nil
}

func readGzip(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // G304: a snapshot or undo step inside the history dir
	if err != nil {
		return nil, err //nolint:wrapcheck // the *PathError names the file; callers say what it holds
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	defer func() { _ = zr.Close() }()
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	return data, nil
}

func writeGzip(path string, data []byte) error {
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	if _, err := zw.Write(data); err != nil {
		return fmt.Errorf("compress: %w", err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("compress: %w", err)
	}
	return atomicfile.WriteFile(path, zipped.Bytes(), filePerm)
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
