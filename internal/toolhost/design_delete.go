package toolhost

// design_delete.go implements delete_design and delete_design_system.
// Deleting a file is the one project action that needs the user's decision, so
// it is decided here in the tool host and applies to every client: the Agent
// panel's turns ask in the panel, other clients through Env.AskUser.

import (
	"blueline/internal/agent"
	"blueline/internal/docpath"
	"blueline/internal/history"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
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
		if docpath.Canonical(d.Path) != docpath.Canonical(p.FilePath) {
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
		if d.Art {
			if err := c.CheckArtUnused(p.FilePath); err != nil {
				return deletion{}, err
			}
		}
		plan := deletion{kind: kind, path: p.FilePath, project: project, ask: ask}
		if kind.system {
			plan.attached = attachedDesigns(found, p.FilePath)
			bound, err := libraries.BoundTo(project, p.FilePath)
			if err != nil {
				return deletion{}, err
			}
			plan.attached = append(plan.attached, bound...)
		}
		return plan, nil
	}
	return deletion{}, fmt.Errorf("%s is not a design in project %s", p.FilePath, project.Name)
}

// CheckArtUnused fails when designs place artwork from the art file at path,
// naming them: without the file they stop opening.
func (h *Host) CheckArtUnused(path string) error {
	consumers, err := h.SystemConsumers(path)
	if err != nil {
		return err
	}
	var users []string
	for _, consumer := range consumers {
		// The import stays after the last instance goes, so look at what the
		// layers use.
		_, _, imports, _ := consumer.doc.ClipboardDeps(consumer.doc.Children)
		for _, used := range imports {
			if docpath.Canonical(used) == docpath.Canonical(path) {
				users = append(users, projects.ShortPath(consumer.path))
				break
			}
		}
	}
	if users != nil {
		return fmt.Errorf("artwork from %s is placed in %s; remove those instances first, or they will no longer open", filepath.Base(path), textfmt.List(users))
	}
	return nil
}

func attachedDesigns(found []projects.Design, system string) []string {
	var names []string
	for _, d := range found {
		if !d.System && d.Uses != "" && docpath.Canonical(d.Uses) == docpath.Canonical(system) {
			names = append(names, path.Join(d.Folder, d.Name))
		}
	}
	return names
}

// performDeletion removes the design after the user allowed it.
func (c *toolCall) performDeletion(plan deletion) (any, error) {
	if c.endedTurns[c.clientID] {
		return nil, errors.New("this agent turn ended before the file was deleted")
	}
	open := projects.OpenDesigns{
		Current: func(path string) ([]byte, error) {
			if key := c.sessionKey(path); key != "" {
				return c.sessions[key].Doc.Bytes()
			}
			return nil, nil
		},
		Keep:  func(path string, data []byte) { c.env.RecordVersion(path, data, history.BeforeDelete) },
		Close: c.env.CloseDesign,
	}
	if err := open.Delete(plan.path); err != nil {
		return nil, err
	}
	for _, turn := range c.turns {
		turn.changes = slices.DeleteFunc(turn.changes, func(change *Change) bool {
			return docpath.Canonical(change.Path) == docpath.Canonical(plan.path)
		})
	}
	result := map[string]any{"ok": true, "filePath": plan.path, "deleted": true}
	if plan.kind.system {
		result["attachedDesigns"] = append([]string{}, plan.attached...)
	}
	return result, nil
}
