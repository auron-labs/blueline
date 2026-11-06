package editor

// design_system_tokens.go implements import_tokens and export_tokens: the
// editor's token JSON exchange as tools. Parsing, planning, validation and
// export are pen's; these only choose the system and mode.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"penpoc/internal/pen"
)

// tokenMode is the theme a token exchange reads or writes: the system's
// default modes, with mode set on axis. Like the editor's dialog, axis
// defaults to "mode", else the system's first axis.
func tokenMode(d *pen.Document, axis, mode string) pen.Theme {
	theme := d.DefaultTheme()
	if strings.TrimSpace(mode) == "" {
		return theme
	}
	theme[d.ModeAxis(axis)] = strings.TrimSpace(mode)
	return theme
}

func tokenDiagnostics(report *pen.TokenImport) []map[string]string {
	out := []map[string]string{}
	for _, d := range report.Diagnostics {
		out = append(out, map[string]string{"path": d.Path, "message": d.Message})
	}
	return out
}

func (h *toolHost) importTokens(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string          `json:"filePath"`
		Tokens   json.RawMessage `json:"tokens"`
		Axis     string          `json:"axis"`
		Mode     string          `json:"mode"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || len(p.Tokens) == 0 {
		return nil, fmt.Errorf("import_tokens: filePath and tokens required")
	}
	source, err := pen.ParseDesignTokens(p.Tokens)
	if err != nil {
		return nil, fmt.Errorf("import_tokens: %w", err)
	}
	s, err := h.openSystemSession(turn, "import_tokens", p.FilePath)
	if err != nil {
		return nil, err
	}
	copyFrom := s.doc.DefaultTheme()
	theme := tokenMode(s.doc, p.Axis, p.Mode)
	apply := func() (any, error) {
		plan, err := s.ws.ImportDesignTokens(source, theme, copyFrom)
		if err != nil {
			return nil, fmt.Errorf("import_tokens: %w; nothing was changed%s", err, diagnosticText(plan))
		}
		s.refresh()
		return map[string]any{
			"ok": true, "filePath": p.FilePath, "mode": theme,
			"imported": len(plan.Tokens), "tokens": sortedKeys(plan.Tokens),
			"skipped": plan.Skipped, "diagnostics": tokenDiagnostics(plan),
		}, nil
	}
	if turn != nil {
		return h.editInTurn(turn, p.FilePath, s, apply)
	}
	return apply()
}

func (h *toolHost) importCSSVariables(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
		CSS      string `json:"css"`
		Axis     string `json:"axis"`
		Mode     string `json:"mode"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || strings.TrimSpace(p.CSS) == "" {
		return nil, fmt.Errorf("import_css_variables: filePath and css required")
	}
	s, err := h.openSystemSession(turn, "import_css_variables", p.FilePath)
	if err != nil {
		return nil, err
	}
	apply := func() (any, error) {
		report, err := s.ws.ImportCSSVariables(p.CSS, p.Axis, p.Mode)
		if err != nil {
			return nil, fmt.Errorf("import_css_variables: %w; nothing was changed", err)
		}
		s.refresh()
		return map[string]any{
			"ok": true, "filePath": p.FilePath, "modes": report.Modes,
			"imported": len(report.Tokens), "tokens": report.Tokens,
			"skipped": report.Skipped, "diagnostics": tokenDiagnostics(&pen.TokenImport{Diagnostics: report.Diagnostics}),
		}, nil
	}
	if turn != nil {
		return h.editInTurn(turn, p.FilePath, s, apply)
	}
	return apply()
}

// diagnosticText lists why tokens were skipped, for an import that failed.
func diagnosticText(plan *pen.TokenImport) string {
	if plan == nil || len(plan.Diagnostics) == 0 {
		return ""
	}
	lines := make([]string, len(plan.Diagnostics))
	for i, d := range plan.Diagnostics {
		lines[i] = d.Path + ": " + d.Message
	}
	return " (" + strings.Join(lines, "; ") + ")"
}

func (h *toolHost) exportTokens(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
		Axis     string `json:"axis"`
		Mode     string `json:"mode"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("export_tokens: invalid payload: %w", err)
	}
	s, err := h.openSystemSession(turn, "export_tokens", p.FilePath)
	if err != nil {
		return nil, err
	}
	theme := tokenMode(s.doc, p.Axis, p.Mode)
	for axis, mode := range theme {
		if !slices.Contains(s.doc.Themes[axis], mode) {
			return nil, fmt.Errorf("export_tokens: the system has no %s %q; modes: %s", axis, mode, strings.Join(s.doc.Themes[axis], ", "))
		}
	}
	data, report, err := pen.ExportDesignTokens(s.doc, theme)
	if err != nil {
		return nil, fmt.Errorf("export_tokens: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": p.FilePath, "mode": theme,
		"tokens": json.RawMessage(data), "exported": len(report.Tokens), "diagnostics": tokenDiagnostics(report),
	}, nil
}
