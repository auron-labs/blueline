package toolhost

// design_delete.go implements delete_design and delete_design_system.
// Deleting a file is the one project action that needs the user's decision, so
// it is decided here in the tool host and applies to every client: the Agent
// panel's turns ask in the panel, other clients through askUser.

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type deleteKind struct {
	tool   string // tool name, for errors
	noun   string // what is deleted, for the question
	system bool
}

var (
	deleteDesign       = deleteKind{tool: "delete_design", noun: "design"}
	deleteDesignSystem = deleteKind{tool: "delete_design_system", noun: "design system", system: true}
)

type deletion struct {
	kind     deleteKind
	path     string
	project  projects.Project
	attached []string // names of the designs that use the file, for a system
	ask      func(agent.Permission) (agent.Decision, error)
}

func (d deletion) question() agent.Permission {
	detail := filepath.Base(d.path)
	if d.kind.system {
		detail += "\n\n" + attachedConsequence(d.attached)
	}
	return agent.Permission{Title: "Delete " + d.kind.noun, Kind: "delete", Detail: detail, ForTurn: true}
}

// attachedConsequence says what deleting a system does to the designs that use
// it. They are left as they are; their bindings and components stop resolving.
func attachedConsequence(attached []string) string {
	if len(attached) == 0 {
		return "No designs use it."
	}
	return "Designs using it keep their bindings, but the tokens and components will be missing: " + strings.Join(attached, ", ") + "."
}

// deleteTool waits for the user's answer, so it must not hold the UI thread:
// it runs off it (see tool.offUI) and uses it only for short steps.
func (c *toolCall) deleteTool(kind deleteKind) (any, error) {
	var plan deletion
	var err error
	c.env.OnMain(func() { plan, err = c.planDeletion(kind) })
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
	c.env.OnMain(func() { result, err = c.performDeletion(plan) })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kind.tool, err)
	}
	return result, nil
}

func (c *toolCall) planDeletion(kind deleteKind) (deletion, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
	}](c, func(err error) error { return fmt.Errorf("invalid payload: %w", err) })
	if err != nil {
		return deletion{}, err
	}
	// The scope check on every call skips an empty path.
	if c.turn != nil && !c.turn.allows(p.FilePath) {
		return deletion{}, c.turn.scopeError(p.FilePath)
	}
	project, err := c.projectDesignFile(p.FilePath)
	if err != nil {
		return deletion{}, err
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return deletion{}, err
	}
	for _, d := range found {
		if ble.CanonicalDocumentPath(d.Path) != ble.CanonicalDocumentPath(p.FilePath) {
			continue
		}
		if d.System != kind.system {
			if kind.system {
				return deletion{}, errors.New("this is a design, not a design system; use delete_design")
			}
			return deletion{}, errors.New("design systems cannot be deleted with this tool; use delete_design_system")
		}
		ask := c.env.AskUser
		if c.turn != nil {
			ask = c.turn.ask
		}
		if ask == nil {
			return deletion{}, errNoWindowToAsk
		}
		plan := deletion{kind: kind, path: p.FilePath, project: project, ask: ask}
		if kind.system {
			plan.attached = attachedDesigns(found, p.FilePath)
			bound, err := projects.LibrariesBoundTo(project, p.FilePath)
			if err != nil {
				return deletion{}, err
			}
			plan.attached = append(plan.attached, bound...)
		}
		return plan, nil
	}
	return deletion{}, fmt.Errorf("%s is not a design in project %s", p.FilePath, project.Name)
}

func attachedDesigns(found []projects.Design, system string) []string {
	var names []string
	for _, d := range found {
		if !d.System && d.Uses != "" && ble.CanonicalDocumentPath(d.Uses) == ble.CanonicalDocumentPath(system) {
			names = append(names, path.Join(d.Folder, d.Name))
		}
	}
	return names
}

// performDeletion removes the design after the user allowed it. A final
// version, including edits not yet saved, stays in the design's history, and
// its window closes without keeping a recovery copy.
func (c *toolCall) performDeletion(plan deletion) (any, error) {
	if c.endedTurns[c.clientID] {
		return nil, errors.New("this agent turn ended before the file was deleted")
	}
	var data []byte
	var err error
	if key := c.sessionKey(plan.path); key != "" {
		data, err = c.sessions[key].Doc.Bytes()
	} else {
		data, err = os.ReadFile(plan.path)
	}
	if err != nil {
		return nil, fmt.Errorf("keep a final version of %s: %w", filepath.Base(plan.path), err)
	}
	c.env.RecordVersion(plan.path, data, history.BeforeDelete)
	c.env.CloseDesign(plan.path)
	if err := os.Remove(plan.path); err != nil {
		return nil, fmt.Errorf("delete file: %w", err)
	}
	for _, turn := range c.turns {
		kept := turn.paths[:0]
		for _, path := range turn.paths {
			if ble.CanonicalDocumentPath(path) != ble.CanonicalDocumentPath(plan.path) {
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
