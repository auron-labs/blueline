package editor

// design_delete.go implements delete_design. Deleting a design is the one
// project tool that needs the user's decision, so it is decided here in the
// tool host and applies to every client: the Agent panel's turns ask in the
// panel, other clients through askExternal.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"penpoc/internal/agent"
	"penpoc/internal/history"
	"penpoc/internal/projects"
)

// onMain runs fn on the thread that owns the tool host's state.
func (h *toolHost) onMain(fn func()) {
	if h.dispatch != nil {
		h.dispatch(fn)
		return
	}
	fn()
}

// deletion is a validated delete_design call waiting for the user's decision.
type deletion struct {
	path    string
	project projects.Project
	ask     func(agent.Permission) (agent.Decision, error)
}

// deleteDesignTool deletes a design once the user allows it. Waiting for the
// answer must not hold the UI thread, so it runs off it (see response) and
// uses it only for short steps.
func (h *toolHost) deleteDesignTool(clientID string, payload json.RawMessage) (any, error) {
	var plan deletion
	var err error
	h.onMain(func() { plan, err = h.planDeletion(clientID, payload) })
	if err != nil {
		return nil, fmt.Errorf("delete_design: %w", err)
	}
	decision, err := plan.ask(agent.Permission{Title: "Delete design", Kind: "delete", Detail: filepath.Base(plan.path)})
	if err != nil {
		return nil, fmt.Errorf("delete_design: %w", err)
	}
	if decision == agent.Deny {
		return nil, fmt.Errorf("delete_design: the user declined to delete %s; it was not deleted", filepath.Base(plan.path))
	}
	var result any
	h.onMain(func() { result, err = h.performDeletion(clientID, plan) })
	if err != nil {
		return nil, fmt.Errorf("delete_design: %w", err)
	}
	return result, nil
}

// planDeletion checks the call and finds who to ask, before the user is.
func (h *toolHost) planDeletion(clientID string, payload json.RawMessage) (deletion, error) {
	if h.endedTurns[clientID] {
		return deletion{}, errors.New("this agent turn has ended")
	}
	turn := h.turns[clientID]
	var p struct {
		FilePath string `json:"filePath"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return deletion{}, fmt.Errorf("invalid payload: %w", err)
	}
	if turn != nil && !turn.allows(p.FilePath) {
		return deletion{}, turn.scopeError(p.FilePath)
	}
	project, err := projectDesignFile(p.FilePath)
	if err != nil {
		return deletion{}, err
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return deletion{}, err
	}
	for _, d := range found {
		if canonicalDocumentPath(d.Path) != canonicalDocumentPath(p.FilePath) {
			continue
		}
		if d.System {
			return deletion{}, errors.New("design systems cannot be deleted with this tool")
		}
		ask := h.askExternal
		if turn != nil {
			ask = turn.ask
		}
		if ask == nil {
			return deletion{}, errors.New("there is no window to ask the user in; open the design in Penpoc and retry")
		}
		return deletion{path: p.FilePath, project: project, ask: ask}, nil
	}
	return deletion{}, fmt.Errorf("%s is not a design in project %s", p.FilePath, project.Name)
}

// performDeletion removes the design after the user allowed it. A final
// version, including edits not yet saved, stays in the design's history, and
// its window closes without keeping a recovery copy.
func (h *toolHost) performDeletion(clientID string, plan deletion) (any, error) {
	if h.endedTurns[clientID] {
		return nil, errors.New("this agent turn ended before the design was deleted")
	}
	var data []byte
	var err error
	if key := h.sessionKey(plan.path); key != "" {
		data, err = h.sessions[key].doc.Bytes()
	} else {
		data, err = os.ReadFile(plan.path)
	}
	if err != nil {
		return nil, fmt.Errorf("keep a final version of %s: %w", filepath.Base(plan.path), err)
	}
	if h.recordVersion != nil {
		h.recordVersion(plan.path, data, history.BeforeDelete)
	}
	if h.closeDesign != nil {
		h.closeDesign(plan.path)
	}
	if err := os.Remove(plan.path); err != nil {
		return nil, err
	}
	for _, turn := range h.turns {
		kept := turn.paths[:0]
		for _, path := range turn.paths {
			if canonicalDocumentPath(path) != canonicalDocumentPath(plan.path) {
				kept = append(kept, path)
			}
		}
		turn.paths = kept
	}
	return map[string]any{"ok": true, "filePath": plan.path, "deleted": true}, nil
}
