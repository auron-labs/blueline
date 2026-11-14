package toolhost

// library_update_tools.go implements get_library_update and
// apply_library_update: previewing and applying a newer global revision of a
// vendored component library.

import (
	"errors"
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/projects"
)

func changeEntries(changes []mqt.ComponentChange) []componentEntry {
	out := make([]componentEntry, 0, len(changes))
	for _, change := range changes {
		out = append(out, componentEntry{ID: change.ID, Name: change.Name})
	}
	return out
}

func tokenEntries(tokens []mqt.ContractToken) []map[string]any {
	out := make([]map[string]any, 0, len(tokens))
	for _, token := range tokens {
		out = append(out, map[string]any{"name": token.Name, "type": token.Type})
	}
	return out
}

func diffEntry(diff mqt.LibraryDiff) map[string]any {
	retyped := make([]map[string]any, 0, len(diff.TokensRetyped))
	defaults := make([]map[string]any, 0, len(diff.TokensDefaultChanged))
	for _, r := range diff.TokensRetyped {
		retyped = append(retyped, map[string]any{"name": r.Name, "from": r.From, "to": r.To})
	}
	for _, d := range diff.TokensDefaultChanged {
		defaults = append(defaults, map[string]any{"name": d.Name, "type": d.Type, "from": d.From, "to": d.To})
	}
	return map[string]any{
		"componentsAdded": changeEntries(diff.ComponentsAdded), "componentsRemoved": changeEntries(diff.ComponentsRemoved),
		"componentsChanged": changeEntries(diff.ComponentsChanged),
		"tokensAdded":       tokenEntries(diff.TokensAdded), "tokensRemoved": tokenEntries(diff.TokensRemoved),
		"tokensRetyped": retyped, "tokensDefaultChanged": defaults,
	}
}

func breakingEntries(breaking []projects.DesignBreakage) []map[string]any {
	out := make([]map[string]any, 0, len(breaking))
	for _, design := range breaking {
		usages := []map[string]any{}
		for _, u := range design.Usages {
			usage := map[string]any{"instance": u.Instance, "component": u.Component}
			if u.Removed() {
				usage["problem"] = "the component was removed"
			} else {
				usage["problem"] = "an override addresses a descendant that was removed"
				usage["overridePath"] = u.Path
			}
			usages = append(usages, usage)
		}
		out = append(out, map[string]any{"design": design.Design, "filePath": design.Path, "usages": usages})
	}
	return out
}

func lossEntries(losses []mqt.BindingLoss) []map[string]any {
	out := make([]map[string]any, 0, len(losses))
	for _, loss := range losses {
		out = append(out, map[string]any{"token": loss.Token, "reason": loss.Reason})
	}
	return out
}

// updateTarget is the project and vendored library the update tools act on.
func (c *toolCall) updateTarget(tool, projectPath, ref string) (projects.Project, projects.VendoredLibrary, error) {
	project, err := c.projectAt(projectPath)
	if err != nil {
		return project, projects.VendoredLibrary{}, fmt.Errorf("%s: %w", tool, err)
	}
	lib, err := findVendored(project, ref)
	if err != nil {
		return project, lib, fmt.Errorf("%s: %w", tool, err)
	}
	return project, lib, nil
}

func (c *toolCall) getLibraryUpdate() (any, error) {
	p, err := decode[struct {
		ProjectPath string `json:"projectPath"`
		Library     string `json:"library"`
	}](c, invalidPayload("get_library_update"))
	if err != nil {
		return nil, err
	}
	project, lib, err := c.updateTarget("get_library_update", p.ProjectPath, p.Library)
	if err != nil {
		return nil, err
	}
	store, err := c.libraryStore()
	if err != nil {
		return nil, fmt.Errorf("get_library_update: %w", err)
	}
	plan, err := projects.PlanLibraryUpdate(project, store, lib.Slug)
	if err != nil {
		return nil, fmt.Errorf("get_library_update: %w", err)
	}
	result := map[string]any{
		"ok": true, "library": lib.Name, "slug": lib.Slug, "status": statusEntry(plan.Status),
		"fromRevision": plan.FromRevision, "toRevision": plan.ToRevision,
		"diff": diffEntry(plan.Diff), "breakingUsages": breakingEntries(plan.Breaking), "bindingLosses": lossEntries(plan.BindingLosses),
	}
	switch {
	case plan.Status.UpToDate():
		result["note"] = "The project's copy matches the global library; there is nothing to update."
	case plan.Status.LocallyModified:
		result["note"] = "This copy was edited in the project. Updating replaces those edits, so apply_library_update asks for overwriteLocal after the user agrees."
	}
	return result, nil
}

func (c *toolCall) applyLibraryUpdate() (any, error) {
	p, err := decode[struct {
		ProjectPath    string `json:"projectPath"`
		Library        string `json:"library"`
		OverwriteLocal bool   `json:"overwriteLocal"`
	}](c, invalidPayload("apply_library_update"))
	if err != nil {
		return nil, err
	}
	project, lib, err := c.updateTarget("apply_library_update", p.ProjectPath, p.Library)
	if err != nil {
		return nil, err
	}
	store, err := c.libraryStore()
	if err != nil {
		return nil, fmt.Errorf("apply_library_update: %w", err)
	}
	if status, err := projects.CheckLibrary(lib, store); err == nil && status.UpToDate() {
		return map[string]any{"ok": true, "updated": false, "library": lib.Name, "note": "Already up to date."}, nil
	}
	// The breakage is what the update leaves for the designs, so measure it first.
	var breaking []projects.DesignBreakage
	if plan, err := projects.PlanLibraryUpdate(project, store, lib.Slug); err == nil {
		breaking = plan.Breaking
	}
	result, err := c.ApplyLibraryUpdate(project, store, lib.Slug, p.OverwriteLocal)
	var modified *projects.LocallyModifiedError
	if errors.As(err, &modified) {
		return map[string]any{
			"ok": false, "needsConfirmation": true, "library": lib.Name,
			"message": lib.Name + " has local changes in this project that the update would overwrite. Ask the user whether to overwrite them; only if they agree, call apply_library_update again with overwriteLocal: true. Nothing was changed.",
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("apply_library_update: %w", err)
	}
	out := map[string]any{
		"ok": true, "updated": true, "library": result.Library.Name, "slug": result.Library.Slug, "filePath": result.Library.Path,
		"fromRevision": result.FromRevision, "toRevision": result.ToRevision,
		"droppedBindings": lossEntries(result.Dropped), "breakingUsages": breakingEntries(breaking),
	}
	if len(breaking) > 0 {
		out["note"] = "Some instances in the designs listed in breakingUsages no longer resolve. Fix them with execute (replace or remove the instance, or drop the override) and check_design."
	}
	return out, nil
}
