package tools

// screenshot.go implements `get_screenshot`: the editor's own renderer
// (the one behind PNG export) painted for an agent to look at.

import (
	"errors"
	"fmt"
	"strings"

	"penpoc/internal/pen"
)

const defaultScreenshotScale = 1.0

type ImageResult struct {
	Type     string         `json:"type"` // always "image"
	MimeType string         `json:"mimeType"`
	Data     []byte         `json:"data"` // base64 in JSON
	Info     map[string]any `json:"info,omitempty"`
}

func (c *toolCall) screenshot() (any, error) {
	p, err := decode[struct {
		FilePath string   `json:"filePath"`
		NodeID   string   `json:"nodeId"`
		Scale    *float64 `json:"scale"`
		Region   *struct {
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"region"`
	}](c, invalidPayload("get_screenshot"))
	if err != nil {
		return nil, err
	}
	if p.FilePath == "" {
		return nil, errors.New("get_screenshot: filePath required")
	}
	var region *pen.Rect
	if r := p.Region; r != nil {
		region = &pen.Rect{X: r.X, Y: r.Y, W: r.Width, H: r.Height}
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	data, info, err := s.ScreenshotPNG(strings.TrimSpace(p.NodeID), p.Scale, region)
	if err != nil {
		return nil, fmt.Errorf("get_screenshot: %w", err)
	}
	res := &ImageResult{Type: "image", MimeType: "image/png", Data: data, Info: info}
	s.MarkAgent(false, strings.TrimSpace(p.NodeID))
	res.Info["filePath"] = p.FilePath
	return res, nil
}
