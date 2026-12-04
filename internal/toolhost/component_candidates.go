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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	componentCandidateReportLimit      = 10
	componentCandidateOccurrenceLimit  = 8
	componentCandidateOverrideLimit    = 8
	componentCandidateStringValueBytes = 120
	componentCandidateJSONValueBytes   = 200
	componentCandidatePayloadBytes     = 4 << 10
	componentCandidatesPayloadBytes    = 12 << 10

	// A parsed node, its property maps and slices, and its subtree index entry
	// retain much more than one byte per input byte. Measurements of the
	// multi-screen benchmark were close to len(JSON) plus 640 bytes per node.
	componentScanNodeCostBytes = 640
)

var (
	componentScanCacheBudgetBytes int64 = 32 << 20
	componentScanCacheMaxFiles          = 64
)

type componentScanKey struct {
	open     bool
	document uint64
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
	key   componentScanKey
	data  []byte
	entry *componentScanEntry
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
		key, data, cached, err := componentScanSource(path, snapshot, open)
		if err != nil {
			continue
		}
		var index *ble.SubtreeIndex
		entry := cached
		if entry == nil {
			if hit, ok := c.componentScans.get(canonical, key); ok {
				entry = hit
			}
		}
		if entry != nil {
			if entry.err != nil {
				continue
			}
			index = entry.index
		} else {
			if data == nil {
				if open {
					continue
				}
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
			c.componentScans.put(canonical, key, index, nil, componentScanCost(len(data), index))
		}
		if index != nil {
			inputs = append(inputs, ble.SubtreeIndexInput{FilePath: canonical, Index: index})
		}
	}
	if len(inputs) == 0 {
		return nil
	}
	var relevant []ble.ComponentCandidate
	for _, candidate := range ble.DetectComponentCandidates(inputs) {
		if len(relevant) == componentCandidateReportLimit {
			break
		}
		if len(candidate.Occurrences) == 0 || candidate.Occurrences[0].FilePath != checked {
			continue
		}
		relevant = append(relevant, candidate)
	}
	allowance := componentCandidatePayloadBytes
	if len(relevant) > 0 {
		allowance = min(allowance, componentCandidatesPayloadBytes/len(relevant))
	}
	findings := make([]ble.BindingFinding, 0, len(relevant))
	for _, candidate := range relevant {
		candidateCopy := capComponentCandidateWithin(candidate, allowance)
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

// openComponentSnapshots reads the identity and revision of every open
// design in paths on the owner goroutine. It serializes a document only when
// the cache does not already hold that document revision; a cache hit keeps
// its entry in the snapshot, so concurrent eviction cannot make the scan
// serialize the document after all. Snapshots are keyed by canonical path.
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
			canonical := ble.CanonicalDocumentPath(path)
			scanKey := componentScanKey{open: true, document: s.Doc.InstanceID(), revision: s.Doc.Revision()}
			if entry, ok := c.componentScans.get(canonical, scanKey); ok {
				snapshots[canonical] = componentOpenSnapshot{key: scanKey, entry: entry}
				continue
			}
			data, err := s.Doc.Bytes()
			if err != nil {
				continue
			}
			snapshots[canonical] = componentOpenSnapshot{key: scanKey, data: data}
		}
	})
	return snapshots
}

func componentScanSource(path string, snapshot componentOpenSnapshot, open bool) (componentScanKey, []byte, *componentScanEntry, error) {
	if open {
		return snapshot.key, snapshot.data, snapshot.entry, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return componentScanKey{}, nil, nil, fmt.Errorf("stat design: %w", err)
	}
	return componentScanKey{modified: info.ModTime().UnixNano(), size: info.Size()}, nil, nil, nil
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

func componentScanCost(jsonBytes int, index *ble.SubtreeIndex) int64 {
	cost := int64(jsonBytes)
	if index != nil {
		cost += int64(index.NodeCount()) * componentScanNodeCostBytes
	}
	return max(cost, 1)
}

// capComponentCandidate bounds the wire payload without hiding the match's
// total shape: count, files and the omitted counts still describe everything,
// while the occurrence and override samples give the agent enough locations
// and example values to inspect the design itself. Occurrences are chosen
// across files first so a multi-file candidate does not sample only the
// checked file. Override values keep aligning with the returned occurrences.
func capComponentCandidate(candidate ble.ComponentCandidate) ble.ComponentCandidate {
	return capComponentCandidateWithin(candidate, componentCandidatePayloadBytes)
}

func capComponentCandidateWithin(candidate ble.ComponentCandidate, payloadBytes int) ble.ComponentCandidate {
	if len(candidate.Occurrences) == 0 {
		return candidate
	}
	occurrenceLimit := min(len(candidate.Occurrences), componentCandidateOccurrenceLimit)
	overrideMaximum := min(len(candidate.Overrides), componentCandidateOverrideLimit)
	for {
		for overrideLimit := overrideMaximum; overrideLimit >= 0; overrideLimit-- {
			capped := buildCappedComponentCandidate(candidate, occurrenceLimit, overrideLimit)
			raw, err := json.Marshal(capped)
			if err == nil && len(raw) <= payloadBytes {
				return capped
			}
		}
		if occurrenceLimit == 1 {
			// Occurrence file paths and node ids must stay usable, so a single
			// occurrence with no overrides is the smallest truthful payload.
			return buildCappedComponentCandidate(candidate, 1, 0)
		}
		occurrenceLimit = max(1, occurrenceLimit/2)
	}
}

func buildCappedComponentCandidate(candidate ble.ComponentCandidate, occurrenceLimit, overrideLimit int) ble.ComponentCandidate {
	indices := componentOccurrenceSample(candidate.Occurrences, occurrenceLimit)
	occurrences := make([]ble.ComponentOccurrence, 0, len(indices))
	for _, index := range indices {
		occurrences = append(occurrences, candidate.Occurrences[index])
	}

	out := candidate
	out.Occurrences = occurrences
	out.OccurrencesOmitted = len(candidate.Occurrences) - len(occurrences)
	out.Overrides = nil
	out.OverridesOmitted = len(candidate.Overrides) - min(len(candidate.Overrides), overrideLimit)
	if overrideLimit > 0 {
		limit := min(len(candidate.Overrides), overrideLimit)
		out.Overrides = make([]ble.ComponentOverride, 0, limit)
		for _, original := range candidate.Overrides[:limit] {
			override := original
			values := make([]any, 0, len(indices))
			for _, index := range indices {
				var value any
				if index < len(original.Values) {
					value = original.Values[index]
				}
				values = append(values, compactComponentOverrideValue(value))
			}
			override.ValuesOmitted = max(0, len(original.Values)-len(indices))
			override.Values = values
			out.Overrides = append(out.Overrides, override)
		}
	}
	return out
}

func componentOccurrenceSample(occurrences []ble.ComponentOccurrence, limit int) []int {
	count := min(len(occurrences), limit)
	indices := make([]int, 0, count)
	if count == 0 {
		return indices
	}
	chosen := make([]bool, len(occurrences))
	choose := func(index int) {
		if !chosen[index] && len(indices) < count {
			chosen[index] = true
			indices = append(indices, index)
		}
	}
	choose(0) // the representative occurrence stays first
	files := map[string]bool{occurrences[0].FilePath: true}
	for index := 1; index < len(occurrences) && len(indices) < count; index++ {
		file := occurrences[index].FilePath
		if !files[file] {
			files[file] = true
			choose(index)
		}
	}
	for index := 1; index < len(occurrences) && len(indices) < count; index++ {
		choose(index)
	}
	slices.Sort(indices)
	return indices
}

func compactComponentOverrideValue(value any) any {
	if text, ok := value.(string); ok {
		return truncateComponentValueString(text, componentCandidateStringValueBytes)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("<unserializable %T>", value)
	}
	if len(raw) <= componentCandidateJSONValueBytes {
		return value
	}
	return truncateComponentValueString(string(raw), componentCandidateJSONValueBytes)
}

func truncateComponentValueString(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.ValidString(value[:cut]) {
		cut--
	}
	return fmt.Sprintf("%s… (%d bytes total)", value[:cut], len(value))
}
