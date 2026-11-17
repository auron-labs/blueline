package toolhost

// design_system_attach.go implements attach_design_system: the editor's
// "Choose design system" action as a tool, applied to the open design as one
// undoable edit.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"errors"
	"fmt"
	"strings"
)

func (c *toolCall) attachDesignSystem() (any, error) {
	const required = "attach_design_system: filePath and system required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		System   string `json:"system"`
	}](c, fixedError(required))
	if err != nil || strings.TrimSpace(p.System) == "" {
		return nil, errors.New(required)
	}
	if strings.HasSuffix(strings.ToLower(p.FilePath), ".lib.ble") {
		return nil, fmt.Errorf("attach_design_system: %q is a design system; attach a system to a design", p.FilePath)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("attach_design_system: %w", err)
	}
	systemPath, err := findProjectSystem(project, strings.TrimSpace(p.System))
	if err != nil {
		return nil, fmt.Errorf("attach_design_system: %w", err)
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("attach_design_system: %w", err)
	}
	if s.Doc.DesignSystem() != nil {
		return nil, fmt.Errorf("attach_design_system: %s is a design system; attach a system to a design", p.FilePath)
	}

	// Like the editor, attaching replaces the design's current system as its
	// primary one and keeps the old import, so its bindings still resolve.
	previous := ""
	if meta := s.Doc.Blueline; meta != nil && meta.DesignSystemAlias != "" {
		if ble.CanonicalDocumentPath(s.Doc.ImportPath(meta.DesignSystemAlias)) == ble.CanonicalDocumentPath(systemPath) {
			return attachResult(s, p.FilePath, "", true), nil
		}
		previous = meta.DesignSystemAlias
	}
	apply := func() (any, error) {
		if err := s.WS.AttachDesignSystem(systemPath); err != nil {
			return nil, fmt.Errorf("attach_design_system: %w; nothing was changed", err)
		}
		return attachResult(s, p.FilePath, previous, false), nil
	}
	return c.edit(p.FilePath, s, apply)
}

func attachResult(s *session.Session, filePath, replaced string, unchanged bool) any {
	out := map[string]any{"ok": true, "filePath": filePath, "alias": s.Doc.Blueline.DesignSystemAlias, "designSystem": s.Doc.DesignSystemContext()}
	if unchanged {
		out["unchanged"] = true
	}
	if replaced != "" {
		out["replaced"] = replaced
		// Bindings the new system has no match for stay on the replaced one.
		if left := s.Doc.SystemBindings(replaced); len(left) > 0 {
			out["unmatched"] = left
		}
	}
	return out
}
