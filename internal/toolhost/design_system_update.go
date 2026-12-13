package toolhost

// design_system_update.go implements update_design_system: structured edits to
// a design system's tokens, modes, text styles and notes, applied to the open
// system as one validated, undoable edit.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// openSystemSession returns the open session of the design system at filePath,
// opening it first when it is closed. tool prefixes its errors.
func (h *Host) openSystemSession(turn *agentTurn, tool, filePath string) (*session.Session, error) {
	if !strings.HasSuffix(strings.ToLower(filePath), ".lib.ble") {
		return nil, fmt.Errorf("%s: %q is not a design system (.lib.ble); edit designs with execute", tool, filePath)
	}
	s, err := h.pickOrOpen(turn, filePath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	if s.Doc.DesignSystem() == nil {
		return nil, fmt.Errorf("%s: %s is not a design system; edit designs with execute", tool, filePath)
	}
	return s, nil
}

func (c *toolCall) updateDesignSystem() (any, error) {
	p, err := decode[struct {
		FilePath   string          `json:"filePath"`
		Operations json.RawMessage `json:"operations"`
		Consumers  *bool           `json:"consumers"`
	}](c, invalidPayload("update_design_system"))
	if err != nil {
		return nil, err
	}
	ops, err := ble.ParseSystemOps(p.Operations)
	if err != nil {
		return nil, fmt.Errorf("update_design_system: %w", err)
	}
	s, err := c.openSystemSession(c.turn, "update_design_system", p.FilePath)
	if err != nil {
		return nil, err
	}
	renames, removed := tokenChanges(ops)
	var consumers []SystemConsumer
	if len(renames)+len(removed) > 0 {
		if consumers, err = c.SystemConsumers(p.FilePath); err != nil {
			return nil, fmt.Errorf("update_design_system: %w", err)
		}
	}
	apply := func() (any, error) {
		before := s.Doc.DesignSystemContext()
		err := s.WS.Edit("Update design system", func(d *ble.Document) error { return d.ApplySystemOps(ops) })
		if err != nil {
			return nil, fmt.Errorf("update_design_system: %w; nothing was changed", err)
		}
		out := map[string]any{"ok": true, "filePath": p.FilePath, "applied": len(ops)}
		changed, removed := systemChanges(before, s.Doc.DesignSystemContext())
		out["changed"] = changed
		if len(removed) > 0 {
			out["removed"] = removed
		}
		return out, nil
	}
	result, err := c.edit(p.FilePath, s, apply)
	if err != nil {
		return nil, err
	}
	out := result.(map[string]any)
	if len(renames) > 0 && (p.Consumers == nil || *p.Consumers) {
		changed, failed := c.renameInConsumers(consumers, renames)
		if len(changed) > 0 {
			out["renamedIn"] = changed
		}
		if len(failed) > 0 {
			out["consumerErrors"] = failed
		}
	}
	var referenced []TokenUse
	for _, token := range removed {
		for _, use := range TokenUses(consumers, token) {
			use.Token = token
			referenced = append(referenced, use)
		}
	}
	if len(referenced) > 0 {
		out["stillReferencedBy"] = referenced
	}
	return out, nil
}

func tokenChanges(ops []ble.SystemOp) (renames []TokenRename, removed []string) {
	for _, op := range ops {
		switch op.Op {
		case "renameToken":
			renames = append(renames, TokenRename{op.From, op.To})
		case "removeToken":
			removed = append(removed, op.Name)
		}
	}
	return renames, removed
}

// systemChanges returns the catalogue entries that differ after an edit, so a
// result shows server-computed values without repeating the whole system, and
// the names that no longer exist, by section.
func systemChanges(before, after *ble.DesignSystemContext) (changed *ble.DesignSystemContext, removed map[string][]string) {
	changed = &ble.DesignSystemContext{}
	removed = map[string][]string{}
	if before.Overview != after.Overview {
		changed.Overview = after.Overview
	}
	if !reflect.DeepEqual(before.Themes, after.Themes) {
		changed.Themes = after.Themes
	}
	if !reflect.DeepEqual(before.ActiveTheme, after.ActiveTheme) {
		changed.ActiveTheme = after.ActiveTheme
	}
	changed.Tokens, removed["tokens"] = changedEntries(before.Tokens, after.Tokens)
	changed.TextStyles, removed["textStyles"] = changedEntries(before.TextStyles, after.TextStyles)
	changed.Components, removed["components"] = changedEntries(before.Components, after.Components)
	for section, names := range removed {
		if len(names) == 0 {
			delete(removed, section)
		}
	}
	return changed, removed
}

// changedEntries returns the entries of after that are new or differ from
// before, and the sorted names only before has.
func changedEntries[V any](before, after map[string]V) (changed map[string]V, removed []string) {
	for name, entry := range after {
		if old, ok := before[name]; !ok || !reflect.DeepEqual(old, entry) {
			if changed == nil {
				changed = map[string]V{}
			}
			changed[name] = entry
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			removed = append(removed, name)
		}
	}
	slices.Sort(removed)
	return changed, removed
}
