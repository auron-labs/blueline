package toolhost

import "errors"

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
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"filePath": p.FilePath}
	if p.Bind {
		bound, err := s.WS.ConnectTokens()
		if err != nil {
			return nil, err
		}
		result["boundCount"] = bound
	}
	result["findings"] = s.CheckFindings()
	if s.Doc.DesignSystemContext() == nil {
		result["message"] = "No design system is attached, so values cannot be matched to tokens or components."
	}
	return result, nil
}
