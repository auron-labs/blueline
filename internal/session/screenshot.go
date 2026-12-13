package session

import (
	"blueline/internal/ble"
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"math"
)

// screenshot.go: the editor's own renderer (the one behind PNG export) painted
// for an agent to look at.

const (
	minScreenshotScale   = 0.1
	maxScreenshotScale   = 4.0
	maxScreenshotSide    = 4096   // pixels; larger regions are scaled down
	targetScreenshotSide = 1024.0 // pixels; the default size of the longer side
)

// ScreenshotPNG renders node nodeId, or every top-level node when it is
// empty, as a PNG. A region crops the render: its x and y are relative to the
// node's box with nodeId and are document coordinates without. A nil scale is
// the scale that fits the longer side within about 1024 pixels, never above 1,
// or for a region large enough upscaling to about 1024 pixels so that small
// text stays legible. Scale is clamped to a range that keeps the image
// affordable.
func (s *Session) ScreenshotPNG(nodeID string, scaleArg *float64, region *ble.Rect) ([]byte, map[string]any, error) {
	if scaleArg != nil && (math.IsNaN(*scaleArg) || *scaleArg <= 0) {
		return nil, nil, errors.New("scale must be a positive number")
	}
	if region != nil && (math.IsNaN(region.W) || math.IsNaN(region.H) || region.W <= 0 || region.H <= 0) {
		return nil, nil, errors.New("region width and height must be greater than 0")
	}
	box := s.documentBox()
	if nodeID != "" {
		e := s.Layout().Find(nodeID)
		if e == nil {
			return nil, nil, fmt.Errorf("no node %q; for a node inside an instance use \"instanceId/path\"", nodeID)
		}
		box = s.Layout().Boxes[e]
	}
	if box.W <= 0 || box.H <= 0 {
		return nil, nil, errors.New("nothing to render: the region is empty")
	}
	if region != nil {
		origin := ble.Rect{}
		if nodeID != "" {
			origin = ble.Rect{X: box.X, Y: box.Y}
		}
		box = ble.Rect{X: origin.X + region.X, Y: origin.Y + region.Y, W: region.W, H: region.H}
	}
	fit := targetScreenshotSide / math.Max(box.W, box.H)
	var factor float64
	switch {
	case scaleArg != nil:
		factor = *scaleArg
	case region != nil:
		factor = math.Max(math.Min(maxScreenshotScale, fit), 1)
	default:
		factor = math.Min(fit, 1)
	}
	scale := math.Min(math.Max(factor, minScreenshotScale), maxScreenshotScale)
	if side := math.Max(box.W, box.H) * scale; side > maxScreenshotSide {
		scale *= maxScreenshotSide / side
	}
	img := onWhite(s.renderRegion(box, scale)) // the model sees a page, not a transparent canvas
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, nil, fmt.Errorf("encode screenshot: %w", err)
	}
	info := map[string]any{
		"width": img.Bounds().Dx(), "height": img.Bounds().Dy(), "scale": scale,
		"bounds": BoxInfo(box),
	}
	if nodeID != "" {
		info["nodeId"] = nodeID
	}
	if region != nil {
		info["region"] = BoxInfo(box)
	}
	return buf.Bytes(), info, nil
}

// BoxInfo describes r as x, y, width and height for screenshot metadata.
func BoxInfo(r ble.Rect) map[string]any {
	return map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H}
}
