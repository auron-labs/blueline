package toolhost

// design_system_tokens.go implements import_tokens and export_tokens: the
// editor's token JSON exchange as tools. Parsing, planning, validation and
// export are pen's; these only choose the system and mode.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"maquette/internal/mqt"
	"slices"
	"strings"
)

// tokenMode is the theme a token exchange reads or writes: the system's
// default modes, with mode set on axis. Like the editor's dialog, axis
// defaults to "mode", else the system's first axis.
func tokenMode(d *mqt.Document, axis, mode string) mqt.Theme {
	theme := d.DefaultTheme()
	if strings.TrimSpace(mode) == "" {
		return theme
	}
	theme[d.ModeAxis(axis)] = strings.TrimSpace(mode)
	return theme
}

func tokenDiagnostics(report *mqt.TokenImport) []map[string]string {
	out := make([]map[string]string, 0, len(report.Diagnostics))
	for _, d := range report.Diagnostics {
		out = append(out, map[string]string{"path": d.Path, "message": d.Message})
	}
	return out
}

func (c *toolCall) importTokens() (any, error) {
	const required = "import_tokens: filePath and tokens required"
	p, err := decode[struct {
		FilePath string          `json:"filePath"`
		Tokens   json.RawMessage `json:"tokens"`
		Axis     string          `json:"axis"`
		Mode     string          `json:"mode"`
	}](c, fixedError(required))
	if err != nil || len(p.Tokens) == 0 {
		return nil, errors.New(required)
	}
	source, err := mqt.ParseDesignTokens(p.Tokens)
	if err != nil {
		return nil, fmt.Errorf("import_tokens: %w", err)
	}
	s, err := c.openSystemSession(c.turn, "import_tokens", p.FilePath)
	if err != nil {
		return nil, err
	}
	copyFrom := s.Doc.DefaultTheme()
	theme := tokenMode(s.Doc, p.Axis, p.Mode)
	apply := func() (any, error) {
		plan, err := s.WS.ImportDesignTokens(source, theme, copyFrom)
		if err != nil {
			return nil, fmt.Errorf("import_tokens: %w; nothing was changed%s", err, diagnosticText(plan))
		}
		return map[string]any{
			"ok": true, "filePath": p.FilePath, "mode": theme,
			"imported": len(plan.Tokens), "tokens": slices.Sorted(maps.Keys(plan.Tokens)),
			"skipped": plan.Skipped, "diagnostics": tokenDiagnostics(plan),
		}, nil
	}
	return c.edit(p.FilePath, s, apply)
}

func (c *toolCall) importCSSVariables() (any, error) {
	const required = "import_css_variables: filePath and css required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		CSS      string `json:"css"`
		Axis     string `json:"axis"`
		Mode     string `json:"mode"`
	}](c, fixedError(required))
	if err != nil || strings.TrimSpace(p.CSS) == "" {
		return nil, errors.New(required)
	}
	s, err := c.openSystemSession(c.turn, "import_css_variables", p.FilePath)
	if err != nil {
		return nil, err
	}
	apply := func() (any, error) {
		report, err := s.WS.ImportCSSVariables(p.CSS, p.Axis, p.Mode)
		if err != nil {
			return nil, fmt.Errorf("import_css_variables: %w; nothing was changed", err)
		}
		return map[string]any{
			"ok": true, "filePath": p.FilePath, "modes": report.Modes,
			"imported": len(report.Tokens), "tokens": report.Tokens,
			"skipped": report.Skipped, "diagnostics": tokenDiagnostics(&mqt.TokenImport{Diagnostics: report.Diagnostics}),
		}, nil
	}
	return c.edit(p.FilePath, s, apply)
}

func diagnosticText(plan *mqt.TokenImport) string {
	if plan == nil || len(plan.Diagnostics) == 0 {
		return ""
	}
	lines := make([]string, len(plan.Diagnostics))
	for i, d := range plan.Diagnostics {
		lines[i] = d.Path + ": " + d.Message
	}
	return " (" + strings.Join(lines, "; ") + ")"
}

func (c *toolCall) exportTokens() (any, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		Axis     string `json:"axis"`
		Mode     string `json:"mode"`
	}](c, invalidPayload("export_tokens"))
	if err != nil {
		return nil, err
	}
	s, err := c.openSystemSession(c.turn, "export_tokens", p.FilePath)
	if err != nil {
		return nil, err
	}
	theme := tokenMode(s.Doc, p.Axis, p.Mode)
	for axis, mode := range theme {
		if !slices.Contains(s.Doc.Themes[axis], mode) {
			return nil, fmt.Errorf("export_tokens: the system has no %s %q; modes: %s", axis, mode, strings.Join(s.Doc.Themes[axis], ", "))
		}
	}
	data, report, err := mqt.ExportDesignTokens(s.Doc, theme)
	if err != nil {
		return nil, fmt.Errorf("export_tokens: %w", err)
	}
	return map[string]any{
		"ok": true, "filePath": p.FilePath, "mode": theme,
		"tokens": json.RawMessage(data), "exported": len(report.Tokens), "diagnostics": tokenDiagnostics(report),
	}, nil
}
