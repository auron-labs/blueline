package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"errors"
)

func (c *toolCall) checkDesign() (any, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		Bind     bool   `json:"bind"`
	}](c, invalidPayload("check_design"))
	if err != nil {
		return nil, err
	}
	if p.FilePath == "" {
		return nil, errors.New("check_design: filePath required")
	}
	var s *session.Session
	c.env.OnMain(func() { s, err = c.pickOrOpen(c.turn, p.FilePath) })
	if err != nil {
		return nil, err
	}
	result := map[string]any{"filePath": p.FilePath}
	if p.Bind {
		var bound int
		c.env.OnMain(func() { bound, err = s.WS.ConnectTokens() })
		if err != nil {
			return nil, err
		}
		result["boundCount"] = bound
	}
	c.loadRemoteAssets(s)
	var findings []ble.BindingFinding
	c.env.OnMain(func() { findings = append(s.CheckFindings(), session.FontFallbackFindings(s.MissingFonts())...) })
	findings = append(findings, c.componentCandidateFindings(p.FilePath)...)
	result["findings"] = findings
	var noSystem bool
	c.env.OnMain(func() { noSystem = s.Doc.DesignSystemContext() == nil })
	if noSystem {
		result["message"] = "No design system is attached, so values cannot be matched to tokens or components."
	}
	return result, nil
}
