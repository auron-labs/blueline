package editor

// design_delete.go implements delete_design and delete_design_system.
// Deleting a file is the one project action that needs the user's decision, so
// it is decided here in the tool host and applies to every client: the Agent
// panel's turns ask in the panel, other clients through askExternal.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

// deleteKind is one of the two delete tools: a design or a design system.
type deleteKind struct {
	tool   string // tool name, for errors
	noun   string // what is deleted, for the question
	system bool
}

var (
	deleteDesign       = deleteKind{tool: "delete_design", noun: "design"}
	deleteDesignSystem = deleteKind{tool: "delete_design_system", noun: "design system", system: true}
)

// deletion is a validated delete call waiting for the user's decision.
type deletion struct {
	kind     deleteKind
	path     string
	project  projects.Project
	attached []string // names of the designs that use the file, for a system
	ask      func(agent.Permission) (agent.Decision, error)
}

// question is what the user is asked before the file goes.
func (d deletion) question() agent.Permission {
	detail := filepath.Base(d.path)
	if d.kind.system {
		detail += "\n\n" + attachedConsequence(d.attached)
	}
	return agent.Permission{Title: "Delete " + d.kind.noun, Kind: "delete", Detail: detail}
}

// attachedConsequence says what deleting a system does to the designs that use
// it. They are left as they are; their bindings and components stop resolving.
func attachedConsequence(attached []string) string {
	if len(attached) == 0 {
		return "No designs use it."
	}
	return "Designs using it keep their bindings, but the tokens and components will be missing: " + strings.Join(attached, ", ") + "."
}

// deleteDesignTool deletes a design once the user allows it.
func (h *toolHost) deleteDesignTool(clientID string, payload json.RawMessage) (any, error) {
	return h.deleteTool(deleteDesign, clientID, payload)
}

// deleteDesignSystemTool deletes a design system once the user allows it,
// leaving the designs attached to it as they are.
func (h *toolHost) deleteDesignSystemTool(clientID string, payload json.RawMessage) (any, error) {
	return h.deleteTool(deleteDesignSystem, clientID, payload)
}

// deleteKinds are the tools that wait for the user's decision, by name.
var deleteKinds = map[string]deleteKind{deleteDesign.tool: deleteDesign, deleteDesignSystem.tool: deleteDesignSystem}

// deleteTool waits for the user's answer, so it must not hold the UI thread:
// it runs off it (see response) and uses it only for short steps.
func (h *toolHost) deleteTool(kind deleteKind, clientID string, payload json.RawMessage) (any, error) {
	var plan deletion
	var err error
	h.onMain(func() { plan, err = h.planDeletion(kind, clientID, payload) })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kind.tool, err)
	}
	decision, err := plan.ask(plan.question())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kind.tool, err)
	}
	if decision == agent.Deny {
		return nil, fmt.Errorf("%s: the user declined to delete %s; it was not deleted", kind.tool, filepath.Base(plan.path))
	}
	var result any
	h.onMain(func() { result, err = h.performDeletion(clientID, plan) })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kind.tool, err)
	}
	return result, nil
}

// planDeletion checks the call and finds who to ask, before the user is.
func (h *toolHost) planDeletion(kind deleteKind, clientID string, payload json.RawMessage) (deletion, error) {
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
	project, err := h.projectDesignFile(p.FilePath)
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
		if d.System != kind.system {
			if kind.system {
				return deletion{}, errors.New("this is a design, not a design system; use delete_design")
			}
			return deletion{}, errors.New("design systems cannot be deleted with this tool; use delete_design_system")
		}
		ask := h.askExternal
		if turn != nil {
			ask = turn.ask
		}
		if ask == nil {
			return deletion{}, errors.New("there is no window to ask the user in; open the design in Penpoc and retry")
		}
		plan := deletion{kind: kind, path: p.FilePath, project: project, ask: ask}
		if kind.system {
			plan.attached = attachedDesigns(found, p.FilePath)
		}
		return plan, nil
	}
	return deletion{}, fmt.Errorf("%s is not a design in project %s", p.FilePath, project.Name)
}

// attachedDesigns names the designs that import the system at path.
func attachedDesigns(found []projects.Design, path string) []string {
	var names []string
	for _, d := range found {
		if !d.System && d.Uses != "" && canonicalDocumentPath(d.Uses) == canonicalDocumentPath(path) {
			names = append(names, d.Name)
		}
	}
	return names
}

// performDeletion removes the design after the user allowed it. A final
// version, including edits not yet saved, stays in the design's history, and
// its window closes without keeping a recovery copy.
func (h *toolHost) performDeletion(clientID string, plan deletion) (any, error) {
	if h.endedTurns[clientID] {
		return nil, errors.New("this agent turn ended before the file was deleted")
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
	result := map[string]any{"ok": true, "filePath": plan.path, "deleted": true}
	if plan.kind.system {
		result["attachedDesigns"] = append([]string{}, plan.attached...)
	}
	return result, nil
}
