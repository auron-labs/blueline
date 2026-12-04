package toolhost

// component_candidates.go composes the document model's duplicate-subtree
// detection across a project. Closed files are read without opening editor
// sessions; open files are serialized on the owner goroutine first, so the
// scan itself never reads a mutable document off-thread.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"bytes"
	clist "container/list"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const componentCandidateReportLimit = 10

var (
	componentScanCacheBudgetBytes int64 = 32 << 20
	componentScanCacheMaxFiles          = 64
)

type componentScanKey struct {
	open     bool
	revision uint64
	modified int64
	size     int64
}

type componentScanEntry struct {
	key   componentScanKey
	index *ble.SubtreeIndex
	err   error
	cost  int64
}

// componentScanCache is a small bounded LRU of immutable parsed-document
// indexes. The scan keeps local references for the files in the current run,
// so eviction can only cost a later run work, never correctness.
type componentScanCache struct {
	mu      sync.Mutex
	entries map[string]*clist.Element
	lru     *clist.List
	cost    int64
}

func (c *componentScanCache) get(path string, key componentScanKey) (*componentScanEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		return nil, false
	}
	element, ok := c.entries[path]
	if !ok {
		return nil, false
	}
	entry := element.Value.(*componentScanEntry)
	if entry.key != key {
		return nil, false
	}
	c.lru.MoveToFront(element)
	return entry, true
}

func (c *componentScanCache) put(path string, key componentScanKey, index *ble.SubtreeIndex, err error, cost int64) {
	if cost < 1 {
		cost = 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*clist.Element{}
		c.lru = clist.New()
	}
	if old, ok := c.entries[path]; ok {
		c.cost -= old.Value.(*componentScanEntry).cost
		c.lru.Remove(old)
	}
	entry := &componentScanEntry{key: key, index: index, err: err, cost: cost}
	element := c.lru.PushFront(entry)
	c.entries[path] = element
	c.cost += cost
	for c.cost > componentScanCacheBudgetBytes || len(c.entries) > componentScanCacheMaxFiles {
		back := c.lru.Back()
		if back == nil {
			break
		}
		victim := back.Value.(*componentScanEntry)
		c.cost -= victim.cost
		for path, element := range c.entries {
			if element == back {
				delete(c.entries, path)
				break
			}
		}
		c.lru.Remove(back)
	}
}

type componentOpenSnapshot struct {
	revision uint64
	data     []byte
}

// componentCandidateFindings scans the project containing filePath and turns
// candidates with an occurrence in that design into findings. Detection is
// deliberately best-effort: an unreadable or malformed sibling never makes
// checking the requested design fail.
func (c *toolCall) componentCandidateFindings(filePath string) []ble.BindingFinding {
	root, ok := projects.RootOf(filePath)
	if !ok {
		return nil
	}
	paths, err := ordinaryProjectDesigns(root)
	if err != nil || len(paths) == 0 {
		return nil
	}
	checked := ble.CanonicalDocumentPath(filePath)
	slices.SortFunc(paths, func(a, b string) int {
		ac, bc := ble.CanonicalDocumentPath(a) == checked, ble.CanonicalDocumentPath(b) == checked
		switch {
		case ac && !bc:
			return -1
		case bc && !ac:
			return 1
		default:
			return strings.Compare(a, b)
		}
	})
	snapshots := c.openComponentSnapshots(paths)
	inputs := make([]ble.SubtreeIndexInput, 0, len(paths))
	for _, path := range paths {
		canonical := ble.CanonicalDocumentPath(path)
		snapshot, open := snapshots[canonical]
		key, data, err := componentScanSource(path, snapshot, open)
		if err != nil {
			continue
		}
		var index *ble.SubtreeIndex
		if entry, ok := c.componentScans.get(canonical, key); ok {
			if entry.err != nil {
				continue
			}
			index = entry.index
		} else {
			if data == nil {
				data, err = os.ReadFile(filepath.Clean(path))
				if err != nil {
					continue
				}
			}
			doc, parseErr := ble.Parse(bytes.NewReader(data), filepath.Dir(path))
			if parseErr != nil {
				c.componentScans.put(canonical, key, nil, parseErr, int64(len(data)))
				continue
			}
			index = ble.NewSubtreeIndex(doc)
			c.componentScans.put(canonical, key, index, nil, int64(len(data)))
		}
		if index != nil {
			inputs = append(inputs, ble.SubtreeIndexInput{FilePath: canonical, Index: index})
		}
	}
	if len(inputs) == 0 {
		return nil
	}
	var findings []ble.BindingFinding
	for _, candidate := range ble.DetectComponentCandidates(inputs) {
		if len(findings) == componentCandidateReportLimit {
			break
		}
		if len(candidate.Occurrences) == 0 || candidate.Occurrences[0].FilePath != checked {
			continue
		}
		candidateCopy := candidate
		findings = append(findings, ble.BindingFinding{
			NodeID:    candidate.Occurrences[0].NodeID,
			Kind:      ble.FindingComponentCandidate,
			Problem:   componentCandidateProblem(candidate),
			Candidate: &candidateCopy,
		})
	}
	return findings
}

// ordinaryProjectDesigns lists only the mockup files detection scans. Design
// systems and component libraries use .lib.ble and are intentionally left out.
func ordinaryProjectDesigns(root string) ([]string, error) {
	dir := projects.DesignDir(root)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list project designs: %w", err)
	}
	var paths []string
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if entry.IsDir() || !strings.HasSuffix(name, ".ble") || strings.HasSuffix(name, ".lib.ble") {
			continue
		}
		paths = append(paths, filepath.Join(dir, entry.Name()))
	}
	slices.Sort(paths)
	return paths, nil
}

// openComponentSnapshots serializes every open design in paths on the owner
// goroutine and keys the snapshots by canonical path. The scan later keys its
// cache by the document revision read at the same time.
func (c *toolCall) openComponentSnapshots(paths []string) map[string]componentOpenSnapshot {
	snapshots := map[string]componentOpenSnapshot{}
	c.env.OnMain(func() {
		for _, path := range paths {
			key := c.sessionKey(path)
			if key == "" {
				continue
			}
			s := c.sessions[key]
			if s == nil {
				continue
			}
			data, err := s.Doc.Bytes()
			if err != nil {
				continue
			}
			snapshots[ble.CanonicalDocumentPath(path)] = componentOpenSnapshot{revision: s.Doc.Revision(), data: data}
		}
	})
	return snapshots
}

func componentScanSource(path string, snapshot componentOpenSnapshot, open bool) (componentScanKey, []byte, error) {
	if open {
		return componentScanKey{open: true, revision: snapshot.revision}, snapshot.data, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return componentScanKey{}, nil, fmt.Errorf("stat design: %w", err)
	}
	return componentScanKey{modified: info.ModTime().UnixNano(), size: info.Size()}, nil, nil
}

func componentCandidateProblem(candidate ble.ComponentCandidate) string {
	kind := "copies"
	if candidate.Variant {
		kind = "near-identical copies"
	}
	files := "files"
	if candidate.Files == 1 {
		files = "file"
	}
	return fmt.Sprintf("%d %s of a %d-node subtree in %d %s could be a reusable component", candidate.Count, kind, candidate.Nodes, candidate.Files, files)
}
