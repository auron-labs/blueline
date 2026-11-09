package editor

// screenshot.go implements `get_screenshot`: the editor's own renderer
// (the one behind PNG export) painted for an agent to look at.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"math"
	"strings"

	"penpoc/internal/pen"
)

const (
	defaultScreenshotScale = 1.0
	minScreenshotScale     = 0.1
	maxScreenshotScale     = 4.0
	maxScreenshotSide      = 4096 // pixels; larger regions are scaled down
)

// imageResult is a tool result that the MCP server returns as image content.
type imageResult struct {
	Type     string         `json:"type"` // always "image"
	MimeType string         `json:"mimeType"`
	Data     []byte         `json:"data"` // base64 in JSON
	Info     map[string]any `json:"info,omitempty"`
}

func (h *toolHost) screenshot(turn *agentTurn, payload []byte) (any, error) {
	var p struct {
		FilePath string   `json:"filePath"`
		NodeID   string   `json:"nodeId"`
		Scale    *float64 `json:"scale"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("get_screenshot: invalid payload: %w", err)
	}
	if p.FilePath == "" {
		return nil, errors.New("get_screenshot: filePath required")
	}
	scale := defaultScreenshotScale
	if p.Scale != nil {
		scale = *p.Scale
	}
	s, err := h.pickOrOpen(turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	res, err := s.screenshotPNG(strings.TrimSpace(p.NodeID), scale)
	if err != nil {
		return nil, fmt.Errorf("get_screenshot: %w", err)
	}
	s.markAgent(false, strings.TrimSpace(p.NodeID))
	res.Info["filePath"] = p.FilePath
	return res, nil
}

// screenshotPNG renders node nodeId, or every top-level node when it is
// empty, as a PNG. Scale is clamped to a range that keeps the image
// affordable.
func (s *session) screenshotPNG(nodeID string, scale float64) (*imageResult, error) {
	if math.IsNaN(scale) || scale <= 0 {
		return nil, errors.New("scale must be a positive number")
	}
	s.refresh()
	box := s.documentBox()
	if nodeID != "" {
		e := newLayoutIndex(s.boxes, s.roots).find(s.doc, nodeID)
		if e == nil {
			return nil, fmt.Errorf("no node %q; for a node inside an instance use \"instanceId/path\"", nodeID)
		}
		box = s.boxes[e]
	}
	if box.W <= 0 || box.H <= 0 {
		return nil, errors.New("nothing to render: the region is empty")
	}
	scale = math.Min(math.Max(scale, minScreenshotScale), maxScreenshotScale)
	if side := math.Max(box.W, box.H) * scale; side > maxScreenshotSide {
		scale *= maxScreenshotSide / side
	}
	img := onWhite(s.renderRegion(box, scale)) // the model sees a page, not a transparent canvas
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	info := map[string]any{
		"width": img.Bounds().Dx(), "height": img.Bounds().Dy(), "scale": scale,
		"bounds": boxInfo(box),
	}
	if nodeID != "" {
		info["nodeId"] = nodeID
	}
	return &imageResult{Type: "image", MimeType: "image/png", Data: buf.Bytes(), Info: info}, nil
}

func boxInfo(r pen.Rect) map[string]any {
	return map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H}
}
