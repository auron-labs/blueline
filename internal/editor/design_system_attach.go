package editor

// design_system_attach.go implements attach_design_system: the editor's
// "Choose design system" action as a tool, applied to the open design as one
// undoable edit.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func (h *toolHost) attachDesignSystem(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
		System   string `json:"system"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || strings.TrimSpace(p.System) == "" {
		return nil, errors.New("attach_design_system: filePath and system required")
	}
	if strings.HasSuffix(strings.ToLower(p.FilePath), ".lib.pen") {
		return nil, fmt.Errorf("attach_design_system: %q is a design system; attach a system to a design", p.FilePath)
	}
	project, err := h.project(turn)
	if err != nil {
		return nil, fmt.Errorf("attach_design_system: %w", err)
	}
	systemPath, err := findProjectSystem(project, strings.TrimSpace(p.System))
	if err != nil {
		return nil, fmt.Errorf("attach_design_system: %w", err)
	}
	s, err := h.pickOrOpen(turn, p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("attach_design_system: %w", err)
	}
	if s.doc.DesignSystem() != nil {
		return nil, fmt.Errorf("attach_design_system: %s is a design system; attach a system to a design", p.FilePath)
	}

	// Like the editor, attaching replaces the design's current system as its
	// primary one and keeps the old import, so its bindings still resolve.
	previous := ""
	if meta := s.doc.Penpoc; meta != nil && meta.DesignSystemAlias != "" {
		if canonicalDocumentPath(s.doc.ImportPath(meta.DesignSystemAlias)) == canonicalDocumentPath(systemPath) {
			return attachResult(s, p.FilePath, "", true), nil
		}
		previous = meta.DesignSystemAlias
	}
	apply := func() (any, error) {
		if err := s.ws.AttachDesignSystem(systemPath); err != nil {
			return nil, fmt.Errorf("attach_design_system: %w; nothing was changed", err)
		}
		s.refresh()
		return attachResult(s, p.FilePath, previous, false), nil
	}
	if turn != nil {
		return h.editInTurn(turn, p.FilePath, s, apply)
	}
	return apply()
}

// attachResult describes the design's attached system as get_style does.
func attachResult(s *session, filePath, replaced string, unchanged bool) any {
	out := map[string]any{"ok": true, "filePath": filePath, "alias": s.doc.Penpoc.DesignSystemAlias, "designSystem": s.doc.DesignSystemContext()}
	if unchanged {
		out["unchanged"] = true
	}
	if replaced != "" {
		out["replaced"] = replaced
	}
	return out
}
