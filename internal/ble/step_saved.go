package ble

// step_saved.go exports the undo stack for saving beside a design and loads
// it back. Where the files live is the caller's concern.

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// stepFileVersion is the version of the encoding of a step's content.
const stepFileVersion = 1

// SavedStep is an undo step as it is saved: what a save captured of the stack,
// or what an index of saved steps lists. It shares nothing the workspace can
// change.
type SavedStep struct {
	// ID names the step. Rev grows when the step takes in a later edit, which
	// makes a copy saved earlier out of date.
	ID  string
	Rev int
	// Label and Key are the step's label and coalescing key.
	Label, Key string

	// body is the step's content, nil for a step that was loaded and has not
	// been applied since, which has no content in memory to save.
	body *step
	// load reads the content of a step to load.
	load func() ([]byte, error)
}

// LoadStep returns a saved step whose content read supplies, as Encode made
// it, when the step is first applied.
func LoadStep(id, label, key string, read func() ([]byte, error)) SavedStep {
	return SavedStep{ID: id, Label: label, Key: key, load: read}
}

// ExportHistory captures the undo stack as it is, including the step of a
// gesture in progress, oldest first. Call it from the goroutine that edits the
// document. A step that later edits can still grow is copied, so the result
// may be used from another goroutine while the workspace goes on editing.
func (w *Workspace) ExportHistory() []SavedStep {
	steps := make([]SavedStep, 0, len(w.undo)+1)
	for i, s := range w.undo {
		steps = append(steps, s.export(i == len(w.undo)-1))
	}
	if w.open != nil {
		steps = append(steps, w.open.export(true))
	}
	return steps
}

// export captures s; mutable says a later edit may be merged into it.
func (s *step) export(mutable bool) SavedStep {
	saved := SavedStep{ID: s.id, Rev: s.rev, Label: s.label, Key: s.key}
	switch {
	case s.load != nil:
		// Not read yet, and nothing can change it until then. The loader is
		// kept so a save that cannot find the step's file, as after a rename,
		// can still read its content.
		saved.load = s.load
	case mutable:
		c := *s
		c.nodes, c.lists, c.removed, c.added = maps.Clone(s.nodes), maps.Clone(s.lists), slices.Clone(s.removed), nil
		saved.body = &c
	default:
		saved.body = s
	}
	return saved
}

// LoadHistory makes steps, oldest first, the undo stack, and forgets redo.
// Each step's content is read when undo first reaches it.
func (w *Workspace) LoadHistory(steps []SavedStep) {
	w.undo = make([]*step, len(steps))
	for i, s := range steps {
		w.undo[i] = &step{id: s.ID, label: s.Label, key: s.Key, load: s.load}
	}
	w.redo = nil
}

// stepFile is the content of a saved step. Node text is kept as strings so
// that anything in it can be searched for as text.
type stepFile struct {
	Version int                 `json:"version"`
	Nodes   map[string]string   `json:"nodes,omitempty"`
	Lists   map[string][]string `json:"lists,omitempty"`
	Removed []string            `json:"removed,omitempty"`
	Head    string              `json:"head,omitempty"`
}

// HasContent reports whether the step's content is in memory. It is not for a
// step loaded and not applied since.
func (s SavedStep) HasContent() bool { return s.body != nil }

// Content returns the step's content as Encode makes it: from memory, else
// read through the step's loader.
func (s SavedStep) Content() ([]byte, error) {
	if s.body != nil {
		return s.Encode()
	}
	if s.load == nil {
		return nil, fmt.Errorf("undo step %s has no content", s.ID)
	}
	return s.load()
}

// Encode returns the step's content in the form LoadStep reads back. A step
// whose content is not in memory (see HasContent) is an error.
func (s SavedStep) Encode() ([]byte, error) {
	if s.body == nil {
		return nil, fmt.Errorf("undo step %s has no content in memory", s.ID)
	}
	f := stepFile{Version: stepFileVersion, Nodes: make(map[string]string, len(s.body.nodes)), Lists: s.body.lists, Head: string(s.body.head)}
	for id, line := range s.body.nodes {
		f.Nodes[id] = string(line)
	}
	for _, text := range s.body.removed {
		f.Removed = append(f.Removed, string(text))
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("undo step %s: %w", s.ID, err)
	}
	return data, nil
}

// ensure reads the content of a step loaded from saved history.
func (s *step) ensure() error {
	if s.load == nil {
		return nil
	}
	data, err := s.load()
	if err != nil {
		return err
	}
	var f stepFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("undo step %s: %w", s.id, err)
	}
	if f.Version != stepFileVersion {
		return fmt.Errorf("undo step %s: unsupported version %d", s.id, f.Version)
	}
	s.nodes = make(map[string][]byte, len(f.Nodes))
	for id, line := range f.Nodes {
		s.nodes[id] = []byte(line)
	}
	s.lists = f.Lists
	if s.lists == nil {
		s.lists = map[string][]string{}
	}
	s.removed = make([][]byte, len(f.Removed))
	for i, text := range f.Removed {
		s.removed[i] = []byte(text)
	}
	if f.Head != "" {
		s.head = []byte(f.Head)
	}
	s.load = nil
	return nil
}
