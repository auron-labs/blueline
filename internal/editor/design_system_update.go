package editor

// design_system_update.go implements update_design_system: structured edits to
// a design system's tokens, modes, text styles and notes, applied to the open
// system as one validated, undoable edit.

import (
	"encoding/json"
	"fmt"
	"strings"

	"penpoc/internal/pen"
)

// openSystemSession returns the open session of the design system at filePath,
// opening it first when it is closed. tool prefixes its errors.
func (h *toolHost) openSystemSession(turn *agentTurn, tool, filePath string) (*session, error) {
	if !strings.HasSuffix(strings.ToLower(filePath), ".lib.pen") {
		return nil, fmt.Errorf("%s: %q is not a design system (.lib.pen); edit designs with execute", tool, filePath)
	}
	s, err := h.pickOrOpen(turn, filePath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	if s.doc.DesignSystem() == nil {
		return nil, fmt.Errorf("%s: %s is not a design system; edit designs with execute", tool, filePath)
	}
	return s, nil
}

func (h *toolHost) updateDesignSystem(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath   string          `json:"filePath"`
		Operations json.RawMessage `json:"operations"`
		Consumers  *bool           `json:"consumers"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("update_design_system: invalid payload: %w", err)
	}
	ops, err := pen.ParseSystemOps(p.Operations)
	if err != nil {
		return nil, fmt.Errorf("update_design_system: %w", err)
	}
	s, err := h.openSystemSession(turn, "update_design_system", p.FilePath)
	if err != nil {
		return nil, err
	}
	renames, removed := tokenChanges(ops)
	var consumers []systemConsumer
	if len(renames)+len(removed) > 0 {
		if consumers, err = h.systemConsumers(p.FilePath); err != nil {
			return nil, fmt.Errorf("update_design_system: %w", err)
		}
	}
	apply := func() (any, error) {
		err := s.ws.Edit("Update design system", func(d *pen.Document) error { return d.ApplySystemOps(ops) })
		if err != nil {
			return nil, fmt.Errorf("update_design_system: %w; nothing was changed", err)
		}
		s.refresh()
		return map[string]any{"ok": true, "filePath": p.FilePath, "applied": len(ops), "designSystem": s.doc.DesignSystemContext()}, nil
	}
	var result any
	if turn != nil {
		result, err = h.editInTurn(turn, p.FilePath, s, apply)
	} else {
		result, err = apply()
	}
	if err != nil {
		return nil, err
	}
	out := result.(map[string]any)
	if len(renames) > 0 && (p.Consumers == nil || *p.Consumers) {
		changed, failed := h.renameInConsumers(turn, consumers, renames)
		if len(changed) > 0 {
			out["renamedIn"] = changed
		}
		if len(failed) > 0 {
			out["consumerErrors"] = failed
		}
	}
	var referenced []tokenUse
	for _, token := range removed {
		for _, use := range tokenUses(consumers, token) {
			use.Token = token
			referenced = append(referenced, use)
		}
	}
	if len(referenced) > 0 {
		out["stillReferencedBy"] = referenced
	}
	return out, nil
}

// tokenChanges lists the token renames and removals in ops, in order.
func tokenChanges(ops []pen.SystemOp) (renames []tokenRename, removed []string) {
	for _, op := range ops {
		switch op.Op {
		case "renameToken":
			renames = append(renames, tokenRename{op.From, op.To})
		case "removeToken":
			removed = append(removed, op.Name)
		}
	}
	return renames, removed
}
