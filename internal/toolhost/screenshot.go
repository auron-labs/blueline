package toolhost

// screenshot.go implements `get_screenshot`: the editor's own renderer
// (the one behind PNG export) painted for an agent to look at.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const defaultScreenshotScale = 1.0

// ImageResult is a tool result that MCP clients receive as image content.
type ImageResult struct {
	Type     string         `json:"type"` // always "image"
	MimeType string         `json:"mimeType"`
	Data     []byte         `json:"data"` // base64 in JSON
	Info     map[string]any `json:"info,omitempty"`
}

// DecodeResult reads back a tool result that crossed the tool socket as JSON:
// a string, an *ImageResult, or the JSON itself for anything else.
func DecodeResult(raw json.RawMessage) any {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var image ImageResult
	if json.Unmarshal(raw, &image) == nil && image.Type == "image" {
		return &image
	}
	return raw
}

func (c *toolCall) screenshot() (any, error) {
	p, err := decode[struct {
		FilePath string    `json:"filePath"`
		NodeID   string    `json:"nodeId"`
		Scale    *float64  `json:"scale"`
		Theme    ble.Theme `json:"theme"`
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
	var region *ble.Rect
	if r := p.Region; r != nil {
		region = &ble.Rect{X: r.X, Y: r.Y, W: r.Width, H: r.Height}
	}
	var s *session.Session
	c.env.OnMain(func() { s, err = c.pickOrOpen(c.turn, p.FilePath) })
	if err != nil {
		return nil, err
	}
	c.loadRemoteAssets(s)
	var data []byte
	var info map[string]any
	nodeID := strings.TrimSpace(p.NodeID)
	c.env.OnMain(func() { data, info, err = s.ScreenshotPNG(nodeID, p.Scale, region, p.Theme) })
	if err != nil {
		return nil, fmt.Errorf("get_screenshot: %w", err)
	}
	res := &ImageResult{Type: "image", MimeType: "image/png", Data: data, Info: info}
	c.env.OnMain(func() { s.MarkAgent(false, nodeID) })
	res.Info["filePath"] = p.FilePath
	return res, nil
}
